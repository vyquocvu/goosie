// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package engine

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// maxMovedStack is the number of stack slots that every request for room moves. A larger stack
// moves less often, by as much as it is larger.
const maxMovedStack = 1 << 12

// abandonedStack is stack storage that the interpreter has moved away from.
type abandonedStack struct {
	slots []heap.Value

	// args are the slots that running calls still read their arguments from, in order of start.
	args []stackRange

	// depth is the depth of the outermost interpreter loop whose registers were here.
	depth int
}

// reads reports whether a running call may read the slot i.
func (a *abandonedStack) reads(i int) bool {
	return slices.ContainsFunc(a.args, func(r stackRange) bool {
		return r.start <= i && i < r.end
	})
}

// stackRange is the stack slots from start up to end.
type stackRange struct {
	start, end int
}

// execChecks is the state of the checks of the instructions.
type execChecks struct {
	// steps holds, by frame index, the instruction that the frame started last. Only the first
	// top of them can be valid.
	steps []execStep
	top   int

	observe func(*heap.FuncProto, int)

	// abandoned is the stack storage that interpreter loops may still refer to, ordered by depth.
	abandoned []abandonedStack

	// held says that an interpreter loop has loaded its registers from the current storage, and
	// heldDepth is the depth of the outermost such loop.
	held      bool
	heldDepth int

	// retired is the storage that nothing refers to any more, oldest first, for later moves.
	retired [][]heap.Value

	// args are the arguments of running calls in the current heap.
	args []stackRange

	// requests is the number of requests for room since the stack last moved.
	requests int
}

func (c *execChecks) observeSteps(observe func(*heap.FuncProto, int)) {
	c.observe = observe
}

// execStep is an instruction that a frame started, and the registers before it.
type execStep struct {
	valid bool

	// fp, base and gen identify the frame.
	fp   *heap.FuncProto
	base int
	gen  *generator

	pc   int
	regs []heap.Value
}

// enterChecks forgets the instructions of the running frame and of the frames after it, which
// an interpreter loop that starts or resumes the running frame leaves unchecked.
func (ag *agent) enterChecks() {
	ag.checks.forget(len(ag.frames) - 1)
}

// leaveChecks forgets the instructions of the frames that have ended or been suspended when an
// interpreter loop returns.
func (ag *agent) leaveChecks() {
	ag.checkAbandoned(ag.depth)
	ag.checks.forget(len(ag.frames))
}

// forget forgets the instructions of the frames from the index n on, without keeping their
// values reachable.
func (c *execChecks) forget(n int) {
	for k := n; k < c.top; k++ {
		step := &c.steps[k]
		clear(step.regs)
		*step = execStep{
			regs: step.regs[:0],
		}
	}
	c.top = min(c.top, n)
}

// checkStep checks the instruction that the running frame started last, which continues at pc
// with the registers regs, and records the instruction at pc. fp is the code of the frame.
func (ag *agent) checkStep(fp *heap.FuncProto, pc int, regs []heap.Value) {
	c := &ag.checks
	n := len(ag.frames) - 1
	fr := &ag.frames[n]
	if want := fr.fp.Nregs() + 1; len(regs) != want {
		panic(validationFailure(fp, pc, fmt.Sprintf("register count is %d, want %d", len(regs), want)))
	}
	var first *heap.Value
	if fr.gen != nil {
		first = &fr.gen.regs[0]
	} else {
		first = &ag.stack[fr.base]
	}
	if &regs[0] != first {
		panic(validationFailure(fp, pc, "registers do not belong to the running frame"))
	}
	if i := ag.staleWrite(ag.depth); i >= 0 {
		panic(validationFailure(fp, pc, fmt.Sprintf("wrote stale registers at the stack slot %d before the instruction", i)))
	}
	for r := range regs {
		if heap.IsStale(regs[r]) {
			panic(validationFailure(fp, pc, fmt.Sprintf("register %d has a value read from stale registers", r)))
		}
	}
	ag.checkUninitRegs(fp, fr, pc, regs)
	ag.checkActive(fp)
	ag.holdStack()
	// The frames after the running one have ended.
	c.forget(n + 1)
	c.top = n + 1
	for len(c.steps) < c.top {
		c.steps = append(c.steps, execStep{})
	}
	s := &c.steps[n]
	if s.valid && s.fp == fp && s.base == fr.base && s.gen == fr.gen {
		ag.checkInstr(s, pc, regs)
	}
	s.valid = true
	s.fp, s.base, s.gen, s.pc = fp, fr.base, fr.gen, pc
	// The slot after the registers receives the results that the loop discards.
	s.regs = append(s.regs[:0], regs[:fp.Nregs()]...)
	if c.observe != nil {
		c.observe(fp, pc)
	}
}

// poisonFrameRegs fills frame registers that entry setup leaves uncleared ([Nparams, ClearFrom)
// and [Nclear, Nregs)) with [heap.UninitPoison] so any read before a write fails.
func poisonFrameRegs(regs []heap.Value, fp *heap.FuncProto) {
	nparams := fp.Nparams()
	clearFrom := fp.ClearFrom()
	nclear := fp.Nclear()
	nregs := fp.Nregs()
	for j := nparams; j < clearFrom; j++ {
		regs[j] = heap.UninitPoison
	}
	for j := nclear; j < nregs; j++ {
		regs[j] = heap.UninitPoison
	}
}

// checkUninitRegs verifies that no uninitialized register is read by the instruction at pc and
// that the entry prefix has initialized all skipped [Nparams, ClearFrom) registers before pc.
func (ag *agent) checkUninitRegs(fp *heap.FuncProto, fr *frame, pc int, regs []heap.Value) {
	nparams := fp.Nparams()
	clearFrom := fp.ClearFrom()
	prefixEnd := min(clearFrom, nparams+pc)
	for r := nparams; r < prefixEnd; r++ {
		if heap.IsUninit(regs[r]) {
			panic(validationFailure(fp, pc, fmt.Sprintf("entry prefix register %d is still uninitialized", r)))
		}
	}
	code := fp.Code()
	in := code[pc]
	if in.Op == bytecode.OpCloseUpvals {
		s := execStep{
			base: fr.base,
			gen:  fr.gen,
		}
		for r := int(in.A); r < fp.Nregs(); r++ {
			if heap.IsUninit(regs[r]) && ag.hasOpenUpval(&s, r) {
				panic(validationFailure(fp, pc, fmt.Sprintf("closes upvalue on uninitialized register %d", r)))
			}
		}
		return
	}
	for r := range fp.Nregs() {
		if !heap.IsUninit(regs[r]) {
			continue
		}
		if mayReadAt(code, pc, in, regs, r) {
			panic(validationFailure(fp, pc, fmt.Sprintf("reads uninitialized register %d", r)))
		}
	}
}

func mayReadAt(code []bytecode.Instr, pc int, in bytecode.Instr, regs []heap.Value, r int) bool {
	if in.Op == bytecode.OpRegExpArg && in.A == in.C+2 && r == int(in.A) {
		return false
	}
	if in.Op == bytecode.OpDisposeBegin && r == int(in.B) && !(regs[in.C].IsNumber() && regs[in.C].Number() == 1) {
		return false
	}
	return bytecode.MayRead(code, pc, r)
}

// moveStack moves the values of the stack to fresh heap.
func (ag *agent) moveStack() {
	c := &ag.checks
	c.requests++
	if len(ag.stack) == 0 || ag.stackUsed() > c.requests*maxMovedStack {
		return
	}
	used := ag.stackUsed()
	s := c.storage(min(2*used, len(ag.stack)))
	clear(s[copy(s, ag.stack[:used]):])
	ag.abandonStack()
	ag.stack = s
	ag.stackLimit = stackLimitFor(len(s))
	for _, u := range ag.openUpvals {
		u.Relocate(&s[u.Index()])
	}
}

// stackUsed returns the number of stack slots that may have been written.
func (ag *agent) stackUsed() int {
	return min(ag.stackHigh+stackHeadroom, len(ag.stack))
}

// maxRetired is the number of storages that stay out of use before the first one is used again,
// so that a reference that outlives a few moves is caught.
const maxRetired = 8

// storage returns stack storage of n slots whose values the caller must overwrite.
func (c *execChecks) storage(n int) []heap.Value {
	if len(c.retired) < maxRetired {
		return make([]heap.Value, n)
	}
	s := c.retired[0]
	c.retired = slices.Delete(c.retired, 0, 1)
	for i := range s {
		if !sameBits(s[i], heap.StalePoison) {
			panic(fmt.Sprintf("engine: wrote to abandoned storage at the stack slot %d", i))
		}
	}
	if cap(s) < n {
		return make([]heap.Value, n)
	}
	return s[:n]
}

// retire keeps the storage of a, which nothing refers to any more, for a later move.
func (c *execChecks) retire(a abandonedStack) {
	if len(a.args) == 0 && cap(a.slots) <= maxMovedStack && len(c.retired) <= maxRetired {
		c.retired = append(c.retired, a.slots)
	}
}

// abandonStack poisons the storage of the stack, whose values the caller has copied to the
// storage that takes its place. The arguments of running calls stay, as a call may keep reading
// them from where it got them.
func (ag *agent) abandonStack() {
	c := &ag.checks
	a := abandonedStack{
		// The slots above the ones in use have never been written.
		slots: ag.stack[:ag.stackUsed()],
		args:  slices.Clone(c.args),
		depth: c.heldDepth,
	}
	slices.SortFunc(a.args, func(x, y stackRange) int {
		return cmp.Compare(x.start, y.start)
	})
	next := 0
	for _, r := range a.args {
		fillStale(a.slots[next:max(r.start, next)])
		next = max(r.end, next)
	}
	fillStale(a.slots[next:])
	if c.held {
		c.abandoned = append(c.abandoned, a)
	} else {
		c.retire(a)
	}
	c.held = false
	c.args = c.args[:0]
	c.requests = 0
}

// checkClearedStack checks that the stack s, which agents give up for each other, holds no values.
func checkClearedStack(s []heap.Value) {
	for i := range s {
		if !sameBits(s[i], heap.Value{}) {
			panic(fmt.Sprintf("engine: an idle stack holds a value at the slot %d", i))
		}
	}
}

func fillStale(slots []heap.Value) {
	for i := range slots {
		slots[i] = heap.StalePoison
	}
}

// holdStack records that the running interpreter loop has registers in the current heap.
func (ag *agent) holdStack() {
	c := &ag.checks
	if !c.held || ag.depth < c.heldDepth {
		c.held = true
		c.heldDepth = ag.depth
	}
}

// holdArgs keeps args readable when the stack moves, until releaseArgs is called with
// the result. Arguments on the stack must end at its top.
func (ag *agent) holdArgs(args []heap.Value) int {
	c := &ag.checks
	for _, v := range args {
		heap.CheckValue(v)
	}
	n := len(c.args)
	if start := ag.sp - len(args); len(args) > 0 && start >= 0 && ag.sp <= len(ag.stack) && &ag.stack[start] == &args[0] {
		c.args = append(c.args, stackRange{
			start: start,
			end:   ag.sp,
		})
	}
	return n
}

// releaseArgs ends the effect of the call of holdArgs that returned n.
func (ag *agent) releaseArgs(n int) {
	// Moving the stack may have dropped the range.
	ag.checks.args = ag.checks.args[:min(n, len(ag.checks.args))]
}

// staleWrite returns a slot that was written after the stack moved away from it, or -1. It checks
// and forgets the storage that only loops from depth on referred to.
func (ag *agent) staleWrite(depth int) int {
	c := &ag.checks
	for n := len(c.abandoned) - 1; n >= 0 && c.abandoned[n].depth >= depth; n-- {
		a := c.abandoned[n]
		c.abandoned[n] = abandonedStack{}
		c.abandoned = c.abandoned[:n]
		for i := range a.slots {
			if !sameBits(a.slots[i], heap.StalePoison) && !a.reads(i) {
				return i
			}
		}
		c.retire(a)
	}
	return -1
}

// checkAbandoned checks the storage that only loops from depth on referred to.
func (ag *agent) checkAbandoned(depth int) {
	if i := ag.staleWrite(depth); i >= 0 {
		panic(fmt.Sprintf("engine: wrote stale registers at the stack slot %d", i))
	}
}

// checkIdleStack checks the storage that the calls into the engine have moved away from, after
// the outermost one. It drops the stack that the agent kept when nothing uses it, so that the
// stack of the next call is small and moves at every request.
func (ag *agent) checkIdleStack() {
	ag.checkAbandoned(0)
	if ag.sp > 0 || len(ag.openUpvals) > 0 || len(ag.stack) == 0 {
		return
	}
	ag.abandonStack()
	ag.checks.abandoned = nil
	ag.stack = nil
	ag.stackLimit = 0
	ag.stackHigh = 0
}

// checkInstr checks the instruction of s, after which its frame continues at pc with the
// registers regs. A dispatch may include a second instruction or continue at an exception handler.
func (ag *agent) checkInstr(s *execStep, pc int, regs []heap.Value) {
	regs = regs[:len(s.regs)]
	code := s.fp.Code()
	bad, reached := ag.fits(s, regs, pc, s.pc, -1)
	if reached && bad < 0 {
		return
	}
	if second := bytecode.NextPC(code, s.pc); second < len(code) {
		if bytecode.CanFusePair(code, s.pc) {
			b, r := ag.fits(s, regs, pc, s.pc, second)
			if r && b < 0 {
				return
			}
			if r && !reached {
				bad, reached = b, r
			}
		}
		if third := bytecode.NextPC(code, second); third < len(code) && bytecode.CanFuseTriple(code, s.pc) {
			b, r := ag.fits3(s, regs, pc, s.pc, second, third)
			if r && b < 0 {
				return
			}
			if r && !reached {
				bad, reached = b, r
			}
		}
	}
	if code[s.pc].Flags&bytecode.FlagUnrollIncGetIndex != 0 && s.pc+8 < len(code) {
		b, r := ag.fitsRange(s, regs, pc, s.pc, s.pc+8)
		if r && b < 0 {
			return
		}
		if r && !reached {
			bad, reached = b, r
		}
	}
	switch {
	case !reached && code[s.pc].Op.IsTailCall():
		// The callee took the place of the frame.
	case !reached:
		panic(validationFailure(s.fp, s.pc, fmt.Sprintf("continued at %d", pc)))
	default:
		panic(validationFailure(s.fp, s.pc, fmt.Sprintf("changed the register %d and continued at %d", bad, pc)))
	}
}

func (ag *agent) fits3(s *execStep, regs []heap.Value, to, first, second, third int) (bad int, reached bool) {
	code := s.fp.Code()
	if !bytecode.CanContinueAt(code, third, to) {
		return -1, false
	}
	for r := range regs {
		if sameBits(s.regs[r], regs[r]) || bytecode.MayWrite(code, first, r) || bytecode.MayWrite(code, second, r) || bytecode.MayWrite(code, third, r) || ag.hasOpenUpval(s, r) {
			continue
		}
		return r, true
	}
	return -1, true
}

func (ag *agent) fitsRange(s *execStep, regs []heap.Value, to, first, last int) (bad int, reached bool) {
	code := s.fp.Code()
	if !bytecode.CanContinueAt(code, last, to) {
		return -1, false
	}
	for r := range regs {
		if sameBits(s.regs[r], regs[r]) || bytecode.MayWriteRange(code, first, last+1, r) || ag.hasOpenUpval(s, r) {
			continue
		}
		return r, true
	}
	return -1, true
}

// fits reports whether the instructions at first and second of the frame of s, or the one at
// first alone when second is -1, can continue at to, and returns a register that they changed
// without writing it, or -1. The registers of the frame were s.regs before and are regs after.
func (ag *agent) fits(s *execStep, regs []heap.Value, to, first, second int) (bad int, reached bool) {
	code := s.fp.Code()
	var continues bool
	last := first
	if second < 0 {
		continues = bytecode.CanContinueAt(code, first, to)
	} else {
		last = second
		continues = bytecode.CanContinueAt(code, second, to)
	}
	handlerReg := -1
	if !continues {
		// A throw continues at a handler, which receives the thrown value.
		found := false
		for _, h := range s.fp.Handlers {
			if int(h.Target) == to && h.Covers(last) {
				handlerReg = int(h.Reg)
				found = true
				break
			}
		}
		if !found {
			return -1, false
		}
	}
	for r := range regs {
		if sameBits(s.regs[r], regs[r]) || r == handlerReg || bytecode.MayWrite(code, first, r) || second >= 0 && bytecode.MayWrite(code, second, r) || ag.hasOpenUpval(s, r) {
			continue
		}
		return r, true
	}
	return -1, true
}

// hasOpenUpval reports whether a closure or an arguments object shares the register r of the
// frame of s, so that code other than the instruction of s may have changed it.
func (ag *agent) hasOpenUpval(s *execStep, r int) bool {
	ups, index := ag.openUpvals, s.base+r
	if s.gen != nil {
		ups, index = s.gen.openUpvals, r
	}
	_, ok := slices.BinarySearchFunc(ups, index, func(u *heap.Upvalue, i int) int {
		return cmp.Compare(u.Index(), i)
	})
	return ok
}

// validationFailure describes a failed check at pc.
func validationFailure(fp *heap.FuncProto, pc int, msg string) string {
	in := fp.Code()[pc]
	return fmt.Sprintf("engine: %s at %d of %s (%s): %s", in.Op, pc, fp.Name(), fp.File, msg)
}

// checkActive checks that the active context is that of the running frame, whose code is fp.
func (ag *agent) checkActive(fp *heap.FuncProto) {
	if ag.active.realmPart != fp.Realm() {
		panic(fmt.Sprintf("engine: active context is not that of the running frame of %s", fp.Name()))
	}
}

// checkAppend checks that the conditions of the interpreter loop for an append to the array o agree
// with those of the storage operations.
func (cx *ExecutionContext) checkAppend(o *heap.Object) {
	if !heap.ObjectElemsResizable(o) || !heap.RealmNewElementsPlain(cx.realmPart, o) {
		panic("engine: the interpreter loop appends to an array that is not plain")
	}
}

// checkObjectAppend checks the property and storage conditions for a dense append.
func (cx *ExecutionContext) checkObjectAppend(o *heap.Object) {
	if !heap.ObjectIsExtensible(o) || heap.ObjectSharesElements(o) || !heap.ObjectIndicesInElements(o) || !heap.ObjectInheritsNoIndex(o) {
		panic("engine: the interpreter loop appends to an object that is not plain")
	}
}

// sameBits reports whether a and b are the same bits.
func sameBits(a, b heap.Value) bool {
	return heap.SameBits(a, b)
}

const validateExec = heap.ValidateExec
