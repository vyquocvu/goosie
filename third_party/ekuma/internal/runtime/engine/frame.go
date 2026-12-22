// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"
	"sort"
	"strconv"
	"sync"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// frame is the activation of a function written in JavaScript.
// Unused frames have zero values for newTarget, gen, scopes, and isNew. The ordinary call path
// leaves those fields alone. It may leave the other fields behind when popping a frame.
type frame struct {
	fp *heap.FuncProto
	cl *heap.Object
	pc int

	// base is the stack index of register 0. For a generator, whose registers are not on the stack,
	// it is the stack index from which the frame may place the arguments of its calls.
	base int

	this heap.Value

	// ret is the register of the calling frame that receives the result.
	ret int32

	// isNew is set when the function was called as a constructor that creates its own this.
	isNew bool

	// plainReturn permits a fast pop in the caller's realm. The frame has no generator state,
	// has opened no dynamic scopes, creates its own this if it constructs, and has code shorter
	// than heap.PollReturnCodeLen.
	plainReturn bool

	argc int

	// extraBase is the stack index of the arguments beyond the parameters, which stay below
	// the registers when the function needs them, and -1 otherwise.
	extraBase int

	newTarget *heap.Object

	// gen is the generator that the frame is an activation of.
	gen *generator

	_ framePad

	// scopes are the dynamic scopes that with statements open and those that hold the variables
	// of non-strict direct evals, innermost last.
	scopes []*heap.Object
}

// framePad pads frame to 128 bytes on 64-bit builds so frame indexing compiles to a shift.
type framePad [16 * (strconv.IntSize / 64)]byte

// frame must stay a power of two in size: 128 bytes on 64-bit builds and 64 bytes on 32-bit builds.
const (
	expectedFrameSize = 64 * (strconv.IntSize / 32)
	_                 = uint(int(unsafe.Sizeof(frame{})) - expectedFrameSize)
	_                 = uint(expectedFrameSize - int(unsafe.Sizeof(frame{})))
)

// pushScope pushes a dynamic scope onto fr and disables plain returns so frame cleanup
// always clears the scope before reuse.
func (fr *frame) pushScope(o *heap.Object) {
	fr.scopes = append(fr.scopes, o)
	fr.plainReturn = false
}

// attachGenerator binds a generator activation to fr and disables plain returns.
func (fr *frame) attachGenerator(g *generator) {
	fr.gen = g
	fr.scopes = g.scopes
	fr.plainReturn = false
}

// leaveScopes leaves the dynamic scopes of fr beyond the first n. It stays out of line to keep
// exec small.
//
//go:noinline
func (fr *frame) leaveScopes(n int) {
	for len(fr.scopes) > n {
		fr.scopes = heap.WithoutLast(fr.scopes)
	}
}

// thrownErrorKinds maps the error kinds of OpThrowError to [ErrorKind] values.
var thrownErrorKinds = [...]ErrorKind{
	bytecode.ThrowTypeError:      ErrorKindType,
	bytecode.ThrowReferenceError: ErrorKindReference,
}

// primObjects maps the values that OpJumpNotSEqP compares with to their o.
var primObjects = [...]*heap.Object{
	bytecode.PrimUndefined: nil,
	bytecode.PrimNull:      heap.ValueRawObject(heap.Null),
	bytecode.PrimFalse:     heap.ValueRawObject(heap.False),
	bytecode.PrimTrue:      heap.ValueRawObject(heap.True),
}

// maxFrames is the call depth at which a RangeError is thrown.
const maxFrames = 10000

// MaxCallArgs is the maximum number of arguments passed to a call before a RangeError is thrown.
const MaxCallArgs = min(1<<24, limits.DefaultMaxStackSlots)

var tdzObject = heap.NewMarker(nil)

// tdz is the content of a binding that is not initialized yet.
var tdz = heap.RawObjectValue(tdzObject)

type execStatus uint8

const (
	// execReturn: the frame the loop was started for returned.
	execReturn execStatus = iota

	// execThrow: an exception left the frame the loop was started for.
	execThrow

	// execPanic: Go code called by the loop threw. The frames are still in place.
	execPanic

	// execYield: the generator the loop was started for suspended.
	execYield

	// execCatch: unwind found a handler and execution can continue there.
	execCatch
)

// stackHeadroom is the number of values that [agent.ensureStack] keeps free above what it is asked for.
const stackHeadroom = 64

func stackLimitFor(n int) uint {
	if n >= stackHeadroom {
		return uint(n - stackHeadroom + 1)
	}
	return 0
}

// hasStack reports whether the stack already has room for n values and the headroom, updating
// stackHigh on the fast path. Keeping growStack out of this helper lets the large exec loop
// inline the fast-path check.
func (ag *agent) hasStack(n int) bool {
	if uint(n) < ag.stackLimit {
		ag.stackHigh = max(ag.stackHigh, n)
		if validateExec {
			ag.moveStack()
		}
		return true
	}
	return false
}

func (ag *agent) ensureStack(n int) {
	if uint(n) < ag.stackLimit {
		ag.stackHigh = max(ag.stackHigh, n)
		if validateExec {
			ag.moveStack()
		}
		return
	}
	ag.growStack(n)
}

// growStack replaces the stack with a larger one that has room for n values and the headroom.
func (ag *agent) growStack(n int) {
	limit := ag.maxStackSlots
	if limit <= 0 {
		limit = limits.DefaultMaxStackSlots
	}
	if n < 0 || n > limit-stackHeadroom {
		ag.active.ThrowRangeError("maximum call stack size exceeded")
	}
	var s []heap.Value
	if len(ag.stack) == 0 && n+stackHeadroom <= initialStackSize {
		s = takeIdleStack()
	}
	if s == nil {
		size := min(max(n+stackHeadroom, len(ag.stack)*2, initialStackSize), limit)
		if size > poll.Interval/16 {
			ag.Poll()
		}
		s = make([]heap.Value, size)
		heap.Copy(&ag.Poller, s, ag.stack)
	}
	if validateExec {
		ag.abandonStack()
	}
	ag.stack = s
	ag.stackLimit = stackLimitFor(len(s))
	// The open upvalues point into the old stack.
	for _, u := range ag.openUpvals {
		u.Relocate(&s[u.Index()])
	}
	ag.stackHigh = max(ag.stackHigh, n)
}

// idleStacks holds the stacks of initialStackSize slots that agents have given up, all cleared.
var idleStacks sync.Pool

// takeIdleStack returns a stack of initialStackSize cleared slots that an agent has given up, or
// nil if there is none.
func takeIdleStack() []heap.Value {
	s, ok := idleStacks.Get().(*[initialStackSize]heap.Value)
	if !ok {
		return nil
	}
	if validateExec {
		checkClearedStack(s[:])
	}
	return s[:]
}

// putIdleStack gives up the stack s of initialStackSize cleared slots for any agent to take.
func putIdleStack(s []heap.Value) {
	if validateExec {
		checkClearedStack(s)
	}
	idleStacks.Put((*[initialStackSize]heap.Value)(s))
}

// maxIdleStack is the number of stack slots that the stack keeps between calls into the engine.
const maxIdleStack = 1 << 16

// maxIdleFrames is the capacity kept after two consecutive shallow calls.
const maxIdleFrames = 2048

// releaseStack gives up the stack when nothing uses it and it has initialStackSize slots.
// Otherwise, it moves the values in use to a smaller stack, of at least initialStackSize slots,
// when the stack is larger than maxIdleStack.
func (ag *agent) releaseStack() {
	if ag.sp == 0 && len(ag.openUpvals) == 0 && len(ag.stack) == initialStackSize {
		// clearStale has cleared the stack.
		putIdleStack(ag.stack)
		ag.stack = nil
		ag.stackLimit = 0
		ag.stackHigh = 0
	}
	if validateExec {
		ag.checkIdleStack()
	}
	if len(ag.stack) <= maxIdleStack || ag.sp+stackHeadroom > maxIdleStack {
		return
	}
	if ag.sp == 0 && len(ag.openUpvals) == 0 {
		if validateExec {
			ag.abandonStack()
		}
		ag.stack = nil
		ag.stackLimit = 0
		ag.stackHigh = 0
		return
	}
	s := make([]heap.Value, max(ag.sp+stackHeadroom, initialStackSize))
	copy(s, ag.stack[:ag.sp])
	if validateExec {
		ag.abandonStack()
	}
	ag.stack = s
	ag.stackLimit = stackLimitFor(len(s))
	ag.stackHigh = ag.sp
	// The open upvalues point into the old stack.
	for _, u := range ag.openUpvals {
		u.Relocate(&s[u.Index()])
	}
}

// clearStale clears the stack slots and frames above the ones in use, which the calls since the
// outermost call into the engine started may have left values in.
func (ag *agent) clearStale() {
	if len(ag.stack) > maxIdleStack && ag.sp+stackHeadroom <= maxIdleStack {
		ag.releaseStack()
	} else {
		clear(ag.stack[ag.sp:min(ag.stackHigh+stackHeadroom, len(ag.stack))])
		ag.stackHigh = ag.sp
	}
	n := len(ag.frames)
	if ag.framesHigh > maxIdleFrames {
		ag.deepCall = true
	}
	clear(ag.frames[n:min(ag.framesHigh, cap(ag.frames))])
	ag.framesHigh = n
}

// releaseFrames counts only outermost exits. Running jobs can clear stale frames
// several times during the same call.
func (ag *agent) releaseFrames() {
	if !ag.deepCall && ag.lastCallShallow {
		if len(ag.frames) == 0 && cap(ag.frames) > maxIdleFrames {
			ag.frames = nil
		}
		if len(ag.natives) == 0 && cap(ag.natives) > maxIdleFrames {
			ag.natives = nil
		}
	}
	ag.lastCallShallow = !ag.deepCall
	ag.deepCall = false
}

// appendFrame appends a frame whose fields the caller must initialize. The frames have room for
// at most maxFrames, which the caller does not exceed.
func (ag *agent) appendFrame() *frame {
	n := len(ag.frames)
	if n >= maxFrames {
		panic("engine: too many frames")
	}
	if n == cap(ag.frames) {
		frames := make([]frame, n+1, min(max(2*n, 1), maxFrames))
		copy(frames, ag.frames)
		ag.frames = frames
	} else {
		ag.frames = ag.frames[:n+1]
	}
	ag.framesHigh = max(ag.framesHigh, len(ag.frames))
	return &ag.frames[n]
}

// pushFrame starts the activation of the closure f, whose argc arguments are already at base.
// It returns the stack index of register 0 of the new frame.
func (ag *agent) pushFrame(f *heap.Object, this heap.Value, base, argc int, ret int32, isNew bool, newTarget *heap.Object) int {
	// execFast builds the same frame inline. So do two cases in exec: OpApplyFwd, when the
	// callee needs no surplus arguments, and OpNew, for a constructor and for the constructor
	// that it forwards its arguments to.
	fp := heap.ObjectFn(f).Code()
	fp.Prepare()
	extraBase := -1
	if argc > fp.Nparams() && fp.NeedsExtra() {
		// The surplus arguments stay where they are, and the registers start above them.
		extraBase = base + fp.Nparams()
		newBase := base + argc
		ag.ensureStack(newBase + fp.Nregs() + 1)
		// The parameters move above the surplus arguments, so the two places do not overlap.
		stack := ag.stack
		for i := range fp.Nparams() {
			stack[newBase+i] = stack[base+i]
		}
		base = newBase
	} else {
		ag.ensureStack(base + fp.Nregs() + 1)
	}
	if from, to := fp.FirstCleared(argc), fp.Nclear(); from < to {
		clearFrameRegs(ag.stack[base:], from, to)
	}
	if validateExec {
		poisonFrameRegs(ag.stack[base:], fp)
	}
	fr := ag.appendFrame()
	fr.fp, fr.cl, fr.this, fr.newTarget, fr.gen, fr.scopes = fp, f, this, newTarget, nil, nil
	fr.pc, fr.base, fr.ret, fr.isNew, fr.argc, fr.extraBase = 0, base, ret, isNew, argc, extraBase
	n := len(ag.frames) - 1
	fr.plainReturn = n > 0 && (isNew || newTarget == nil) && ag.frames[n-1].fp.Realm() == fp.Realm() && fp.PlainReturn()
	ag.sp = base + fp.Nregs() + 1
	return base
}

func clearFrameRegs(regs []heap.Value, first, end int) {
	for j := first; j < end; j++ {
		if !regs[j].IsUndefined() {
			regs[j] = heap.Value{}
		}
	}
}

// frameRegs returns fr's registers, including the slot for discarded results.
// The slice is only valid until stack growth or reentry.
func (ag *agent) frameRegs(fr *frame) []heap.Value {
	return slices.Clip(fr.registers(ag.stack))
}

// placeCallArgs returns the stack index of the argc outgoing arguments starting at firstReg.
// The caller's register slice stays valid.
func (ag *agent) placeCallArgs(firstReg, argc int) int {
	fr := &ag.frames[len(ag.frames)-1]
	if fr.gen == nil {
		return fr.base + firstReg
	}
	base := fr.base
	ag.ensureStack(base + argc)
	heap.Copy(&ag.Poller, ag.stack[base:], slices.Clip(fr.gen.regs)[firstReg:firstReg+argc])
	return base
}

// placeSpreadArgs copies the arguments in o onto the stack.
func (ag *agent) placeSpreadArgs(cx *ExecutionContext, o *heap.Object, base, pc int) int {
	ag.frames[len(ag.frames)-1].pc = pc
	argc := heap.ObjectElemCount(o)
	if argc > MaxCallArgs {
		cx.ThrowRangeError("too many arguments")
	}
	ag.ensureStack(base + argc)
	heap.PollerCopyElementsTo(&ag.space.Poller, ag.stack[base:base+argc], o)
	return argc
}

// registers returns the registers of fr given its agent's stack.
func (fr *frame) registers(stack []heap.Value) []heap.Value {
	// Keep the storage selection small enough to inline in exec.
	if fr.gen != nil {
		return fr.gen.regs
	}
	return stack[fr.base:][:fr.fp.Nregs()+1]
}

// captureRegister returns the shared upvalue for a register of fr.
func (ag *agent) captureRegister(fr *frame, index int) *heap.Upvalue {
	if fr.gen != nil {
		return fr.gen.findUpval(index)
	}
	return ag.findUpval(fr.base + index)
}

// closeFrameUpvals detaches captured registers of fr starting at from.
func (ag *agent) closeFrameUpvals(fr *frame, from int) {
	if fr.gen != nil {
		fr.gen.closeUpvals(from)
	} else if len(ag.openUpvals) > 0 {
		ag.closeUpvals(fr.base + from)
	}
}

// extraArgs returns the arguments of the frame fr beyond its parameters.
// The result is only valid until the stack grows.
func (ag *agent) extraArgs(fr *frame) []heap.Value {
	if fr.gen != nil {
		return fr.gen.extra
	}
	if fr.extraBase < 0 {
		return nil
	}
	return ag.stack[fr.extraBase : fr.extraBase+fr.argc-fr.fp.Nparams()]
}

// findUpval returns the upvalue for the stack slot index.
func (ag *agent) findUpval(index int) *heap.Upvalue {
	i := len(ag.openUpvals)
	const tail = 4
	if i > 2*tail && ag.openUpvals[i-tail].Index() > index {
		// Every slot in the tail is above index.
		i = sort.Search(i-tail, func(j int) bool {
			return ag.openUpvals[j].Index() > index
		})
	} else {
		for i > 0 && ag.openUpvals[i-1].Index() > index {
			i--
		}
	}
	if i > 0 && ag.openUpvals[i-1].Index() == index {
		return ag.openUpvals[i-1]
	}
	u := heap.NewOpenUpvalue(&ag.stack[index], index)
	n := len(ag.openUpvals)
	if n-i > poll.Interval || n >= poll.Interval && n == cap(ag.openUpvals) {
		next := poll.MakeSliceCap[*heap.Upvalue](&ag.Poller, n+1, max(n+1, n+n/4))
		heap.Copy(&ag.Poller, next, ag.openUpvals[:i])
		next[i] = u
		heap.Copy(&ag.Poller, next[i+1:], ag.openUpvals[i:])
		ag.openUpvals = next
		return u
	}
	ag.openUpvals = append(ag.openUpvals, nil)
	copy(ag.openUpvals[i+1:], ag.openUpvals[i:])
	ag.openUpvals[i] = u
	return u
}

// closeUpvals detaches the upvalues that refer to the stack from index from on.
func (ag *agent) closeUpvals(from int) {
	n := len(ag.openUpvals)
	for n > 0 && ag.openUpvals[n-1].Index() >= from {
		ag.openUpvals[n-1].Close()
		ag.openUpvals[n-1] = nil
		n--
	}
	ag.openUpvals = ag.openUpvals[:n]
}

// unwind finds the handler for the pending exception, dropping the frames that have none.
// It returns execCatch at a handler, or the completion that left the frame at stop.
func (ag *agent) unwind(stop int) (heap.Value, execStatus) {
	if len(ag.frames) <= stop {
		return heap.Undefined, execThrow
	}
	for {
		n := len(ag.frames) - 1
		fr := &ag.frames[n]
		pc := int32(fr.pc - 1)
		closing := heap.ValueRawObject(ag.thrown) == closeSignal
		for _, h := range fr.fp.Handlers {
			if pc < h.Start || pc >= h.End || (closing && !h.Finally) {
				continue
			}
			// The registers from h.Reg on belong to the scopes the handler leaves,
			// so their captured variables are detached before h.Reg is overwritten.
			ag.closeFrameUpvals(fr, int(h.Reg))
			regs := ag.frameRegs(fr)
			regs[h.Reg] = ag.thrown
			if h.Finally && !closing && ag.captureThrowSites {
				regs[h.Reg] = ag.saveException()
			}
			ag.thrown = heap.Undefined
			ag.dropNatives(n)
			fr.pc = int(h.Target)
			if n := int(h.Scopes); n < len(fr.scopes) {
				fr.leaveScopes(n)
			}
			ag.sp = fr.top()
			return heap.Undefined, execCatch
		}
		var closeValue heap.Value
		if fr.gen != nil {
			closeValue = fr.gen.complete()
		} else if len(ag.openUpvals) > 0 {
			ag.closeUpvals(fr.base)
		}
		*fr = frame{}
		ag.frames = ag.frames[:n]
		if n == stop {
			if closing {
				ag.thrown = heap.Undefined
				ag.dropNatives(n)
				return closeValue, execReturn
			}
			return heap.Undefined, execThrow
		}
	}
}

// top returns the first stack index above the registers of the frame.
func (fr *frame) top() int {
	if fr.gen != nil {
		return fr.base
	}
	return fr.base + fr.fp.Nregs() + 1
}

// run executes the top frame until the frame at index stop returns, and returns its value.
// An exception that leaves that frame is thrown to the Go caller. r is the realm of the frame.
func (cx *ExecutionContext) run(stop int, r *heap.RealmPart) heap.Value {
	v, ok := cx.runFrame(stop, r)
	if !ok {
		panic(errThrow)
	}
	return v
}

// runFrame executes the frame at stop, whose realm is r, until it returns, yields, or unwinds with an
// exception. An unwound frame leaves the exception pending and returns false.
// At the depth limit, the frames from stop are dropped and a RangeError is thrown.
func (cx *ExecutionContext) runFrame(stop int, r *heap.RealmPart) (heap.Value, bool) {
	if cx.depth >= limits.MaxEngineDepth {
		cx.unwindTo(stop)
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	cx.depth++
	// The frames may belong to other realms than the code that started the loop.
	saved, outer := cx.active, cx.callerRealm
	cx.callerRealm = cx.realmPart
	for {
		if r != cx.active.realmPart {
			executionContextOf(r).activate()
		}
		v, st := cx.exec(stop)
		if validateExec {
			cx.leaveChecks()
		}
		if st == execPanic {
			v, st = cx.unwind(stop)
			if st == execCatch {
				r = cx.frames[len(cx.frames)-1].fp.Realm()
				continue
			}
		}
		cx.depth--
		cx.callerRealm = outer
		saved.activate()
		return v, st != execThrow
	}
}

// throwReturnError throws in the caller's realm after the constructor at frame n returns.
func (cx *ExecutionContext) throwReturnError(stop, n, pc int, kind ErrorKind, msg string) {
	r := cx.callerRealm
	if n > stop {
		r = cx.frames[n-1].fp.Realm()
	}
	cx.frames[n].pc = pc
	cx.recordThrow(executionContextOf(r).NewError(kind, msg))
	// The constructor has returned. Unwind from before its handlers.
	cx.frames[n].pc = 0
	panic(errThrow)
}

// restArray returns the arguments of fr starting at index start as a fresh array.
func (cx *ExecutionContext) restArray(fr *frame, start int) *heap.Object {
	n := min(fr.argc, fr.fp.Nparams())
	extra := cx.extraArgs(fr)
	if start >= n {
		return cx.NewArrayCopy(extra[start-n:])
	}
	args := MakeValues(cx, int64(fr.argc-start))
	Copy(cx, args, cx.frameRegs(fr)[start:n])
	Copy(cx, args[n-start:], extra)
	return cx.NewArray(args)
}

// unbindPlain returns the target and the this value that a call of the bound function f
// passes its arguments to, following bound functions without bound arguments.
func (ag *agent) unbindPlain(f *heap.Object) (*heap.Object, heap.Value) {
	var this heap.Value
	for i, b := int64(0), heap.ObjectFn(f).Bound(); b != nil && len(b.Args()) == 0; i, b = i+1, heap.ObjectFn(f).Bound() {
		ag.PollAt(i)
		f, this = b.Target(), b.This()
	}
	return f, this
}

// unbind returns the function that a tail call of f ends up calling, with its this value and
// the stack index and count of its arguments, for the argc arguments at argBase on the stack.
// It unwraps bound functions, callable proxies (with or without an apply trap), and
// Function.prototype.call, Function.prototype.apply, and Reflect.apply from any realm.
func (cx *ExecutionContext) unbind(f *heap.Object, this heap.Value, argBase, argc int) (*ExecutionContext, *heap.Object, heap.Value, int, int) {
	hops := 0
	var steps int64
	for f != nil && heap.ObjectFn(f) != nil {
		if steps&15 == 15 {
			cx.PollStep()
			if steps&(poll.Interval-1) == poll.Interval-1 {
				cx.Poll()
			}
		}
		steps++
		if b := heap.ObjectFn(f).Bound(); b != nil {
			head := f
			boundTotal := 0
			for {
				if k := len(b.Args()); k > MaxCallArgs-boundTotal {
					cx.Run(func() {
						cx.ThrowRangeError("too many arguments")
					})
				} else {
					boundTotal += k
				}
				f, this = b.Target(), b.This()
				if f == nil || heap.ObjectFn(f) == nil {
					break
				}
				b = heap.ObjectFn(f).Bound()
				if b == nil {
					break
				}
				if steps&15 == 15 {
					cx.PollStep()
					if steps&(poll.Interval-1) == poll.Interval-1 {
						cx.Poll()
					}
				}
				steps++
			}
			if boundTotal > 0 {
				if argc > MaxCallArgs-boundTotal {
					cx.Run(func() {
						cx.ThrowRangeError("too many arguments")
					})
				}
				dst := max(argBase, cx.sp)
				cx.ensureStack(dst + argc + boundTotal)
				CopyWithin(cx, cx.stack[dst+boundTotal:dst+boundTotal+argc], cx.stack[argBase:argBase+argc], true)
				pos := boundTotal
				for i, cur := int64(0), head; cur != f; i++ {
					cx.PollAt(i)
					cb := heap.ObjectFn(cur).Bound()
					if k := len(cb.Args()); k > 0 {
						pos -= k
						Copy(cx, cx.stack[dst+pos:], cb.Args())
					}
					cur = cb.Target()
				}
				argBase = dst
				argc += boundTotal
			}
			continue
		}
		if heap.ObjectClass(f) == heap.ClassProxy {
			st := heap.ObjectExtState(f).(*heap.ProxyState)
			if st.Handler() == nil {
				cx.Run(func() {
					cx.throwRevoked("apply")
				})
			}
			if heap.PollerInterrupted(&cx.space.Poller) {
				cx.Poll()
			}
			if hops >= limits.MaxEngineDepth {
				cx.Run(func() {
					cx.ThrowRangeError("maximum call stack size exceeded")
				})
			}
			hops++
			target, handler := st.Target(), st.Handler()
			prevSP := cx.sp
			if argBase+argc > cx.sp {
				cx.ensureStack(argBase + argc)
				cx.sp = argBase + argc
			}
			var trap *heap.Object
			cx.Run(func() {
				trap = cx.proxyTrap(handler, heap.KeyApply)
			})
			cx.sp = prevSP
			if trap == nil {
				f = target
				continue
			}
			var argArray *heap.Object
			cx.Run(func() {
				argArray = cx.NewArray(cloneValues(cx, cx.stack[argBase:argBase+argc]))
			})
			argBase = cx.sp
			cx.ensureStack(argBase + 3)
			cx.stack[argBase] = heap.RawObjectValue(target)
			cx.stack[argBase+1] = this
			cx.stack[argBase+2] = heap.RawObjectValue(argArray)
			argc = 3
			f, this = trap, heap.RawObjectValue(handler)
			continue
		}
		info := heap.ObjectFn(f).Info()
		if info == nil || info.Realm() == nil {
			break
		}
		r := info.Realm()
		switch f {
		case heap.RealmIntrinsic(r, heap.IntrinsicFunctionPrototypeCall):
			if !this.IsCallable() {
				return cx, f, this, argBase, argc
			}
			if r != cx.realmPart {
				cx = cx.contextOf(r)
			}
			f, this = heap.ValueRawObject(this), heap.Undefined
			if argc > 0 {
				this = cx.stack[argBase]
				argBase++
				argc--
			}
			continue
		case heap.RealmIntrinsic(r, heap.IntrinsicFunctionPrototypeApply):
			if !this.IsCallable() {
				return cx, f, this, argBase, argc
			}
			thisArg := heap.Undefined
			if argc > 0 {
				thisArg = cx.stack[argBase]
			}
			var a heap.Value
			hasList := false
			if argc > 1 {
				if a = cx.stack[argBase+1]; !a.IsNullish() {
					if !a.IsObject() {
						return cx, f, this, argBase, argc
					}
					hasList = true
				}
			}
			if r != cx.realmPart {
				cx = cx.contextOf(r)
			}
			f, this = heap.ValueRawObject(this), thisArg
			argBase = cx.sp
			extra := tailCalleeRegs(f)
			if !hasList {
				argc = 0
			} else if o := heap.ValueRawObject(a); heap.ObjectElementsPlain(o) {
				argc = heap.ObjectElemCount(o)
				if argc > MaxCallArgs {
					cx.Run(func() {
						cx.ThrowRangeError("too many arguments")
					})
				}
				cx.ensureStack(argBase + argc + extra)
				heap.PollerCopyElementsTo(&cx.space.Poller, cx.stack[argBase:argBase+argc], o)
			} else if !heap.ObjectIsSparse(o) && heap.ObjectHolesAreAbsent(o) && heap.ObjectLength(o) > MaxCallArgs {
				cx.Run(func() {
					cx.ThrowRangeError("too many arguments")
				})
			} else if ta, n, ok := cx.tailTypedArray(r, a); ok {
				argc = n
				cx.ensureStack(argBase + argc + extra)
				heap.RealmCopyTypedArrayTo(cx.realmPart, cx.stack[argBase:argBase+argc], ta)
			} else {
				argc = cx.tailArrayLike(r, a, argBase, extra)
			}
			continue
		case heap.RealmIntrinsic(r, heap.IntrinsicReflectApply):
			if argc < 3 {
				return cx, f, this, argBase, argc
			}
			target := cx.stack[argBase]
			thisArg := cx.stack[argBase+1]
			a := cx.stack[argBase+2]
			if !target.IsCallable() || !a.IsObject() {
				return cx, f, this, argBase, argc
			}
			if r != cx.realmPart {
				cx = cx.contextOf(r)
			}
			f, this = heap.ValueRawObject(target), thisArg
			argBase = cx.sp
			extra := tailCalleeRegs(f)
			if o := heap.ValueRawObject(a); heap.ObjectElementsPlain(o) {
				argc = heap.ObjectElemCount(o)
				if argc > MaxCallArgs {
					cx.Run(func() {
						cx.ThrowRangeError("too many arguments")
					})
				}
				cx.ensureStack(argBase + argc + extra)
				heap.PollerCopyElementsTo(&cx.space.Poller, cx.stack[argBase:argBase+argc], o)
			} else if !heap.ObjectIsSparse(o) && heap.ObjectHolesAreAbsent(o) && heap.ObjectLength(o) > MaxCallArgs {
				cx.Run(func() {
					cx.ThrowRangeError("too many arguments")
				})
			} else if ta, n, ok := cx.tailTypedArray(r, a); ok {
				argc = n
				cx.ensureStack(argBase + argc + extra)
				heap.RealmCopyTypedArrayTo(cx.realmPart, cx.stack[argBase:argBase+argc], ta)
			} else {
				argc = cx.tailArrayLike(r, a, argBase, extra)
			}
			continue
		}
		break
	}
	return cx, f, this, argBase, argc
}

// tailCalleeRegs returns the stack slots that replaceFrame needs above the arguments of f.
func tailCalleeRegs(f *heap.Object) int {
	if f == nil || heap.ObjectFn(f) == nil {
		return 0
	}
	c := heap.ObjectFn(f).Code()
	if c == nil || c.IsGenerator() || c.IsAsync() || heap.ObjectFn(f).IsClassConstructor() {
		return 0
	}
	c.Prepare()
	return c.Nregs() + 1
}

// tailTypedArray returns the TypedArray state and length of a in realm r when its elements can
// be copied directly during tail call unwrapping.
func (cx *ExecutionContext) tailTypedArray(r *heap.RealmPart, a heap.Value) (*heap.TypedArray, int, bool) {
	if heap.ObjectClass(heap.ValueRawObject(a)) != heap.ClassTypedArray {
		return nil, 0, false
	}
	rcx := cx.contextOf(r)
	lr := heap.RealmLookup(rcx.realmPart, heap.ValueRawObject(a), rcx.Key(heap.KeyLength))
	if lr.Kind() != heap.LookupSlot {
		return nil, 0, false
	}
	_, getter, _ := heap.SpaceReadNamedSlot(rcx.space, heap.ValueRawObject(a), lr.Holder(), lr.Prop(), nil)
	if getter != rcx.Intrinsic(heap.IntrinsicTypedArrayPrototypeLengthGetter) {
		return nil, 0, false
	}
	ta := heap.ObjectExtState(heap.ValueRawObject(a)).(*heap.TypedArray)
	if ta.ElementType().IsBigInt() {
		return nil, 0, false
	}
	n, _ := ta.Length()
	if n > MaxCallArgs {
		rcx.Run(func() {
			rcx.ThrowRangeError("too many arguments")
		})
	}
	if heap.PollerInterrupted(&rcx.space.Poller) {
		rcx.Poll()
	}
	return ta, n, true
}

// tailArrayLike implements CreateListFromArrayLike for an object v in the realm r during
// tail call unwrapping, writing the elements directly into the stack starting at dstBase.
// extra reserves stack space above the arguments for the callee's frame.
func (cx *ExecutionContext) tailArrayLike(r *heap.RealmPart, v heap.Value, dstBase, extra int) int {
	rcx := cx.contextOf(r)
	if prev := rcx.activate(); prev != rcx {
		defer prev.activate()
	}
	n := numconv.ToLength(rcx.ToNumber(rcx.GetV(v, rcx.Key(heap.KeyLength))))
	if n == 0 {
		return 0
	}
	limit := int(min(n, int64(MaxCallArgs)))
	prevSP := cx.sp
	defer func() {
		cx.sp = prevSP
	}()
	reserved := InitialArrayLikeCap(n)
	if ta, ok := heap.ObjectTypedArrayState(heap.ValueRawObject(v)); ok {
		if taLen, ok := ta.Length(); ok && n <= int64(MaxCallArgs) && limit <= taLen {
			reserved = limit
		}
	}
	cx.ensureStack(dstBase + reserved + extra)
	cx.sp = dstBase + reserved
	for i := range limit {
		rcx.PollStep()
		if i == reserved {
			reserved = min(reserved*2, limit)
			cx.ensureStack(dstBase + reserved + extra)
			cx.sp = dstBase + reserved
		}
		val := rcx.Index(v, uint32(i))
		cx.stack[dstBase+i] = val
	}
	if n > int64(MaxCallArgs) {
		rcx.ThrowRangeError("too many arguments")
	}
	return limit
}

// replaceFrame pushes a frame of f at start for the argc arguments at argBase on the stack,
// taking the place of a retired tail-calling frame whose result goes to ret. It reports false,
// changing nothing, when f is not an ordinary function written in JavaScript.
func (cx *ExecutionContext) replaceFrame(f *heap.Object, this heap.Value, start, argBase, argc int, ret int32) bool {
	if f == nil || heap.ObjectFn(f) == nil {
		return false
	}
	if c := heap.ObjectFn(f).Code(); c == nil || c.IsGenerator() || c.IsAsync() || heap.ObjectFn(f).IsClassConstructor() {
		return false
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	end := max(cx.sp, argBase+argc)
	if argBase != start {
		CopyWithin(cx, cx.stack[start:start+argc], cx.stack[argBase:argBase+argc], start > argBase)
	}
	cx.pushFrame(f, this, start, argc, ret, false, nil)
	// Nothing above the new frame is in use any more.
	if cx.sp < end {
		poll.Clear(&cx.Poller, cx.stack[cx.sp:end])
	}
	return true
}

// frameBase returns the stack index of the registers of the running frame.
func (ag *agent) frameBase() int {
	return ag.frames[len(ag.frames)-1].base
}

// reload returns the registers of the running frame after a call that may have moved the stack.
func (ag *agent) reload(regs []heap.Value, base int, fp *heap.FuncProto) []heap.Value {
	if validateExec {
		ag.checkActive(fp)
	}
	if fp.HeapRegs() {
		return regs
	}
	if validateExec {
		ag.holdStack()
	}
	return ag.stack[base : base+len(regs)]
}

// loopHolds reports whether the comparison of the loop jump op, one of [bytecode.OpLoopLt]
// through [bytecode.OpLoopGe], holds for x and y.
func (cx *ExecutionContext) loopHolds(op bytecode.Opcode, x, y heap.Value) bool {
	switch op {
	case bytecode.OpLoopLt:
		return cx.compare(x, y, true) == heap.CmpLess
	case bytecode.OpLoopLe:
		c := cx.compare(y, x, false)
		return c == heap.CmpGreater || c == heap.CmpEqual
	case bytecode.OpLoopGt:
		return cx.compare(y, x, false) == heap.CmpLess
	default:
		c := cx.compare(x, y, true)
		return c == heap.CmpGreater || c == heap.CmpEqual
	}
}

// loopHoldsK reports whether the comparison of the loop jump op, one of [bytecode.OpLoopLtK]
// through [bytecode.OpLoopGeK], holds for x and the number k.
func (cx *ExecutionContext) loopHoldsK(op bytecode.Opcode, x, k heap.Value) bool {
	if !x.IsNumber() {
		x = cx.ToNumeric(cx.ToPrimitive(x, HintNumber))
		if !x.IsNumber() {
			c := cx.compareBigIntMixed(x, k)
			switch op {
			case bytecode.OpLoopLtK:
				return c == heap.CmpLess
			case bytecode.OpLoopLeK:
				return c == heap.CmpLess || c == heap.CmpEqual
			case bytecode.OpLoopGtK:
				return c == heap.CmpGreater
			default:
				return c == heap.CmpGreater || c == heap.CmpEqual
			}
		}
	}
	switch op {
	case bytecode.OpLoopLtK:
		return x.Number() < k.Number()
	case bytecode.OpLoopLeK:
		return x.Number() <= k.Number()
	case bytecode.OpLoopGtK:
		return x.Number() > k.Number()
	default:
		return x.Number() >= k.Number()
	}
}

// loopHoldsP reports whether the comparison of the loop jump op, one of [bytecode.OpLoopSEqP]
// through [bytecode.OpLoopNotNullish], holds for x and the operand c.
func (ag *agent) loopHoldsP(op bytecode.Opcode, x heap.Value, c int32) bool {
	switch op {
	case bytecode.OpLoopSEqP:
		return heap.ValueRawObject(x) == primObjects[c]
	case bytecode.OpLoopSNeP:
		return heap.ValueRawObject(x) != primObjects[c]
	case bytecode.OpLoopNullish:
		return x.IsNullish() || c != 0 && heap.ValueIsHTMLDDA(x)
	default:
		return !x.IsNullish() && (c == 0 || !heap.ValueIsHTMLDDA(x))
	}
}
