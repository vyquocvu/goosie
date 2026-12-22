// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"
	"sort"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

type genState uint8

const (
	genSuspendedStart genState = iota
	genSuspendedYield
	genRunning
	genCompleted
)

// ResumeMode is the way a suspended generator is continued.
type ResumeMode uint8

const (
	ResumeNext   ResumeMode = bytecode.ResumeNext
	ResumeThrow  ResumeMode = bytecode.ResumeThrow
	ResumeReturn ResumeMode = bytecode.ResumeReturn
)

// closeSignal is thrown through a suspended generator to make it return:
// only finally handlers intercept it. A JavaScript finally block saves the return value in its frame.
var closeSignal = heap.NewMarker(nil)

// generator is the suspended activation of a generator or async function.
// Its registers are not on the stack, so that closures can keep referring to them.
type generator struct {
	// object is the generator object, or the promise of an async function.
	object *heap.Object

	f     *heap.Object
	fp    *heap.FuncProto // The linked code carries the body's bound context across suspensions.
	this  heap.Value
	argc  int
	extra []heap.Value

	state genState
	pc    int
	regs  []heap.Value

	// scopes are the with scopes that are open at the suspension.
	scopes []*heap.Object

	// resumeReg receives the value passed to the resumption.
	resumeReg int32

	// mode is how the generator was resumed, for the code after a yield to look at.
	mode ResumeMode

	// awaiting is set when the suspension is an await and not a yield.
	awaiting bool

	// delegating is set when the code after the suspension handles every way of resuming itself.
	delegating bool

	closeValue heap.Value

	// openUpvals are the upvalues that point into regs, ordered by register index.
	openUpvals []*heap.Upvalue

	// async is the state of an async function or async generator.
	async *asyncState
}

// complete releases the activation and returns its pending return value.
func (g *generator) complete() heap.Value {
	if len(g.openUpvals) > 0 {
		g.closeUpvals(0)
	}
	v := g.closeValue
	*g = generator{
		state: genCompleted,
		async: g.async,
	}
	return v
}

// completeAt is complete for a return, and keeps the position after it.
func (g *generator) completeAt(pc int) {
	g.complete()
	g.pc = pc
}

// bodyContext returns the execution context of the generator's own realm.
func (g *generator) bodyContext() *ExecutionContext {
	return executionContextOf(g.fp.Realm())
}

func (g *generator) findUpval(index int) *heap.Upvalue {
	i := len(g.openUpvals)
	if i > 0 && g.openUpvals[i-1].Index() > index {
		i = sort.Search(i-1, func(j int) bool {
			return g.openUpvals[j].Index() > index
		})
	}
	if i > 0 && g.openUpvals[i-1].Index() == index {
		return g.openUpvals[i-1]
	}
	u := heap.NewOpenUpvalue(&g.regs[index], index)
	g.openUpvals = slices.Insert(g.openUpvals, i, u)
	return u
}

// closeUpvals detaches the upvalues that refer to the registers from index from on.
func (g *generator) closeUpvals(from int) {
	n := len(g.openUpvals)
	for n > 0 && g.openUpvals[n-1].Index() >= from {
		n--
		g.openUpvals[n].Close()
	}
	clear(g.openUpvals[n:])
	g.openUpvals = g.openUpvals[:n]
}

// newGenerator creates the activation of the generator or async function f without an object.
func newGenerator(cx *ExecutionContext, f *heap.Object, this heap.Value, args []heap.Value) *generator {
	fp := heap.ObjectFn(f).Code()
	fp.Prepare()
	g := &generator{
		f:    f,
		fp:   fp,
		this: this,
		argc: len(args),
		regs: make([]heap.Value, fp.Nregs()+1),
	}
	Copy(cx, g.regs[:fp.Nparams()], args)
	if validateExec {
		poisonFrameRegs(g.regs, fp)
	}
	if len(args) > fp.Nparams() && fp.NeedsExtra() {
		g.extra = cloneValues(cx, args[fp.Nparams():])
	}
	return g
}

// pushGenerator creates the activation of a generator or async generator for a call of f and
// pushes its frame, so that the caller can run it up to its initial suspension, which creates
// the generator object.
func (cx *ExecutionContext) pushGenerator(f *heap.Object, this heap.Value, args []heap.Value, ret int32) {
	if len(cx.frames) >= maxFrames {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	g := newGenerator(cx, f, this, args)
	if g.fp.IsAsync() {
		g.async = &asyncState{}
	}
	cx.pushGenFrame(g, ret)
}

// newGeneratorObject creates the generator object of g, whose parameters are instantiated.
func (cx *ExecutionContext) newGeneratorObject(g *generator) *heap.Object {
	r := g.fp.Realm()
	rcx := g.bodyContext()
	proto := rcx.Intrinsic(heap.IntrinsicGeneratorPrototype)
	if g.async != nil {
		proto = rcx.Intrinsic(heap.IntrinsicAsyncGeneratorPrototype)
	}
	if p := cx.GetV(heap.RawObjectValue(g.f), cx.Key(heap.KeyPrototype)); p.IsObject() {
		proto = heap.ValueRawObject(p)
	}
	o := heap.NewObjectWithState(heap.SpaceShapeForRealm(cx.space, proto, r), heap.ClassGenerator, g)
	g.object = o
	return o
}

// pushGenFrame pushes the frame that continues g at g.pc.
func (ag *agent) pushGenFrame(g *generator, ret int32) {
	if validateExec {
		// The body can move the stack before its frame ends.
		ag.moveStack()
	}
	base := ag.sp
	fr := ag.appendFrame()
	fr.fp = g.fp
	fr.cl = g.f
	fr.pc = g.pc
	fr.base = base
	fr.this = g.this
	fr.ret = ret
	fr.isNew = false
	fr.argc = g.argc
	fr.extraBase = -1
	fr.newTarget = nil
	fr.attachGenerator(g)
	g.state = genRunning
}

// callCoroutine calls the generator, async function or async generator f from Go.
func (cx *ExecutionContext) callCoroutine(f *heap.Object, this heap.Value, args []heap.Value) heap.Value {
	c := heap.ObjectFn(f).Code()
	if c.IsAsync() && !c.IsGenerator() {
		return cx.callAsync(f, this, args)
	}
	sp := cx.sp
	cx.pushGenerator(f, this, args, 0)
	r := cx.run(len(cx.frames)-1, c.Realm())
	cx.sp = sp
	return r
}

// resume continues the suspended generator g. It returns the yielded or returned value
// and whether g completed. An exception that leaves g is thrown.
func (g *generator) resume(caller *ExecutionContext, mode ResumeMode, v heap.Value) (heap.Value, bool) {
	switch g.state {
	case genRunning:
		caller.ThrowTypeError("generator is already running")
	case genCompleted:
		switch mode {
		case ResumeThrow:
			caller.Throw(v)
		case ResumeReturn:
			return v, true
		}
		return heap.Undefined, true
	case genSuspendedStart:
		switch mode {
		case ResumeThrow:
			g.complete()
			caller.Throw(v)
		case ResumeReturn:
			g.complete()
			return v, true
		}
	}
	// The limits are checked while g can still be resumed later.
	if len(caller.frames) >= maxFrames || caller.depth >= limits.MaxEngineDepth {
		caller.ThrowRangeError("maximum call stack size exceeded")
	}
	sp := caller.sp
	started := g.state == genSuspendedYield
	g.mode = mode
	caller.pushGenFrame(g, 0)
	stop := len(caller.frames) - 1
	if started {
		g.regs[g.resumeReg] = v
		caller.thrown = heap.Undefined
	}
	if started && mode != ResumeNext && !g.delegating {
		// The code after an await or a plain yield does not look at the mode: deliver
		// a throw or a return as an exception at the suspension.
		switch mode {
		case ResumeThrow:
			if caller.captureThrowSites {
				caller.thrownAt = throwSite{
					code: g.fp.Func,
					pc:   g.pc - 1,
				}
			}
			caller.thrown = v
		case ResumeReturn:
			g.closeValue = v
			caller.thrown = heap.RawObjectValue(closeSignal)
		}
		g.mode = ResumeNext
		r, status := caller.unwind(stop)
		if status != execCatch {
			caller.sp = sp
			if status == execReturn {
				return r, true
			}
			panic(errThrow)
		}
	}
	r, ok := caller.runFrame(stop, g.fp.Realm())
	caller.sp = sp
	if !ok {
		caller.dropNatives(stop)
		panic(errThrow)
	}
	return r, g.state == genCompleted
}

// isSyncGenerator reports whether v is a generator object that is not an async generator.
func isSyncGenerator(v heap.Value) bool {
	if !v.IsObject() {
		return false
	}
	g, _ := heap.ObjectExtState(heap.ValueRawObject(v)).(*generator)
	return g != nil && g.async == nil
}

// ResumeGenerator continues the generator gen with the value v and returns the iterator result.
// It reports false, without running anything, when gen is not a generator.
func (cx *ExecutionContext) ResumeGenerator(gen heap.Value, mode ResumeMode, v heap.Value) (heap.Value, bool) {
	var g *generator
	if gen.IsObject() {
		g, _ = heap.ObjectExtState(heap.ValueRawObject(gen)).(*generator)
	}
	if g == nil || g.async != nil {
		return heap.Undefined, false
	}
	r, done := g.resume(cx, mode, v)
	if !done {
		if g.delegating {
			// yield* passes the result object of the inner iterator through.
			return r, true
		}
		// Yield creates its result before returning to the resuming method's realm.
		return g.bodyContext().CreateIterResultObject(r, false), true
	}
	return cx.CreateIterResultObject(r, true), true
}
