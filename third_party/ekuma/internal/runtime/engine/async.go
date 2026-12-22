// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// maxIdleAsyncRequests is the number of queued async generator requests that the storage of
// asyncState.queue keeps room for when the queue drains.
const maxIdleAsyncRequests = 64

// asyncState is the state of an async generator beyond that of a generator.
type asyncState struct {
	// queue holds the pending [[AsyncGeneratorQueue]] requests from head on.
	queue []asyncGeneratorRequest
	head  int

	// draining is set in the state draining-queue, while the generator is completed.
	draining bool
}

func (a *asyncState) isEmpty() bool {
	return a.head >= len(a.queue)
}

func (a *asyncState) front() *asyncGeneratorRequest {
	return &a.queue[a.head]
}

func (a *asyncState) enqueue(r asyncGeneratorRequest) {
	a.queue = append(a.queue, r)
}

func (a *asyncState) dequeue(cx *ExecutionContext) asyncGeneratorRequest {
	r := a.queue[a.head]
	a.queue[a.head] = asyncGeneratorRequest{}
	a.head++
	if a.isEmpty() {
		if cap(a.queue) > maxIdleAsyncRequests {
			a.queue = nil
		} else {
			a.queue = heap.Truncated(a.queue, 0)
		}
		a.head = 0
	} else if a.head >= maxIdleAsyncRequests && a.head*2 >= len(a.queue) {
		n := len(a.queue) - a.head
		if n < cap(a.queue)/4 {
			q := make([]asyncGeneratorRequest, n, 2*n)
			Copy(cx, q, a.queue[a.head:])
			a.queue = q
			a.head = 0
		} else {
			Copy(cx, a.queue[:n], a.queue[a.head:])
			old := a.queue[n:]
			a.queue = a.queue[:n]
			a.head = 0
			Clear(cx, old)
		}
	}
	return r
}

// asyncFunction is the asyncState of every async function, which only marks it as one.
var asyncFunction = &asyncState{}

// asyncGeneratorRequest is an AsyncGeneratorRequest Record.
type asyncGeneratorRequest struct {
	mode       ResumeMode
	value      heap.Value
	capability *PromiseCapability
	env        jobEnvelope
}

type asyncGeneratorState uint8

const (
	asyncGenSuspendedStart asyncGeneratorState = iota
	asyncGenSuspendedYield
	asyncGenExecuting
	asyncGenDrainingQueue
	asyncGenCompleted
)

// asyncGeneratorStateOf returns the [[AsyncGeneratorState]] of g.
func asyncGeneratorStateOf(g *generator) asyncGeneratorState {
	switch g.state {
	case genSuspendedStart:
		return asyncGenSuspendedStart
	case genSuspendedYield:
		// An async generator that waits for a promise is still executing.
		if g.awaiting {
			return asyncGenExecuting
		}
		return asyncGenSuspendedYield
	case genRunning:
		return asyncGenExecuting
	}
	if g.async.draining {
		return asyncGenDrainingQueue
	}
	return asyncGenCompleted
}

// callAsync calls the async function f, which is not an async generator, from Go.
func (cx *ExecutionContext) callAsync(f *heap.Object, this heap.Value, args []heap.Value) heap.Value {
	g := newGenerator(cx, f, this, args)
	g.async = asyncFunction
	body := g.bodyContext()
	var promise *heap.Object
	body.Run(func() {
		promise = body.NewPromiseObject(body.Intrinsic(heap.IntrinsicPromisePrototype))
		g.object = promise
		g.resumeAsyncFunction(body, ResumeNext, heap.Undefined)
	})
	return heap.RawObjectValue(promise)
}

// takeThrown returns the pending exception and clears it.
func (ag *agent) takeThrown() heap.Value {
	e := ag.thrown
	ag.thrown = heap.Undefined
	return e
}

// resumeAfterAwait continues the async function or async generator g after an await.
func (g *generator) resumeAfterAwait(caller *ExecutionContext, mode ResumeMode, v heap.Value) {
	if g.async == asyncFunction {
		g.resumeAsyncFunction(caller, mode, v)
		return
	}
	g.resumeAsync(caller, mode, v)
}

// resumeAsyncFunction runs the async function g, whose context is body, from its suspension until
// it awaits or completes, and settles its promise when it completes.
func (g *generator) resumeAsyncFunction(body *ExecutionContext, mode ResumeMode, v heap.Value) {
	if g.state == genCompleted {
		return
	}
	promise := g.object
	f, fp, this := g.f, g.fp, g.this
	for {
		var r heap.Value
		var done bool
		if !body.protect(func() {
			r, done = g.resume(body, mode, v)
		}) {
			body.rejectPromise(promise, body.takeThrown())
			return
		}
		if done {
			if body.quietJobs().tryResolvePromise(promise, r) {
				return
			}
			// The code that reading then runs sees the function at its return, as does the error
			// for a promise that resolves to itself.
			g.f, g.fp, g.this = f, fp, this
			g.underFrame(func() {
				body.resolvePromise(body.realmPart, promise, r)
			})
			g.complete()
			return
		}
		if g.tryAwait(r, reactionAwait) {
			return
		}
		mode, v = ResumeThrow, body.takeThrown()
	}
}

// underFrame calls f with the frame of g at its suspension or return.
func (g *generator) underFrame(f func()) {
	cx := g.bodyContext()
	n := len(cx.frames)
	if n >= maxFrames {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	state := g.state
	cx.pushGenFrame(g, 0)
	defer func() {
		cx.unwindTo(n)
		g.state = state
	}()
	f()
}

// resumeAsync runs the async generator g from its suspension until it awaits,
// yields with no request left, or completes.
func (g *generator) resumeAsync(caller *ExecutionContext, mode ResumeMode, v heap.Value) {
	a := g.async
	var pacer poll.Pacer
	for {
		pacer.Step(caller)
		var stopped bool
		a.front().env.withContext(caller).enter(func(cx *ExecutionContext) {
			var r heap.Value
			var done bool
			ok := cx.protect(func() {
				r, done = g.resume(cx, mode, v)
			})
			if !ok || done {
				if !ok {
					r = cx.takeThrown()
				}
				// A resume refused at the depth limit consumes only the current request.
				a.draining = g.state == genCompleted
				g.completeAsyncStep(cx, r, !ok, true)
				if a.draining {
					g.drainAsyncQueue(cx)
					stopped = true
					return
				}
			} else if g.awaiting {
				if g.tryAwait(r, reactionAwait) {
					stopped = true
					return
				}
				mode, v = ResumeThrow, cx.takeThrown()
				return
			} else {
				// AsyncGeneratorYield: the generator stays executing while it settles the request.
				g.awaiting = true
				g.completeAsyncStep(g.bodyContext(), r, false, false)
			}
			if a.isEmpty() {
				g.awaiting = false
				stopped = true
				return
			}
			next := a.front()
			mode, v = next.mode, next.value
			if mode == ResumeReturn {
				// AsyncGeneratorUnwrapYieldResumption awaits the value to return.
				var awaited bool
				next.env.withContext(cx).enter(func(*ExecutionContext) {
					awaited = g.tryAwait(v, reactionAwaitReturn)
				})
				if awaited {
					stopped = true
					return
				}
				mode, v = ResumeThrow, cx.takeThrown()
			}
		})
		if stopped {
			return
		}
	}
}

// completeAsyncStep implements AsyncGeneratorCompleteStep for a completion with
// the value v, which is a throw completion when thrown is set.
func (g *generator) completeAsyncStep(stepRealm *ExecutionContext, v heap.Value, thrown, done bool) {
	next := g.async.dequeue(stepRealm)
	if thrown {
		stepRealm.RejectCapability(next.capability, v)
		return
	}
	stepRealm.ResolveCapability(next.capability, stepRealm.CreateIterResultObject(v, done))
}

// drainAsyncQueue implements AsyncGeneratorDrainQueue.
func (g *generator) drainAsyncQueue(stepRealm *ExecutionContext) {
	a := g.async
	var pacer poll.Pacer
	for !a.isEmpty() {
		pacer.Step(stepRealm)
		next := a.front()
		var stopped bool
		next.env.withContext(stepRealm).enter(func(cx *ExecutionContext) {
			switch next.mode {
			case ResumeReturn:
				if g.awaitAsyncReturn(cx) {
					stopped = true
				}
			case ResumeThrow:
				g.completeAsyncStep(cx, next.value, true, true)
			default:
				g.completeAsyncStep(cx, heap.Undefined, false, true)
			}
		})
		if stopped {
			return
		}
	}
	a.draining = false
}

// awaitAsyncReturn implements AsyncGeneratorAwaitReturn and reports whether
// the await was scheduled asynchronously.
func (g *generator) awaitAsyncReturn(stepRealm *ExecutionContext) bool {
	stepRealm.PollStep()
	g.async.draining = true
	v := g.async.front().value
	if !stepRealm.protect(func() {
		stepRealm.awaitValue(v, reactionAction{
			kind:   reactionAsyncGeneratorReturn,
			target: g,
		})
	}) {
		g.completeAsyncStep(stepRealm, stepRealm.takeThrown(), true, true)
		return false
	}
	return true
}

// ResumeAsyncGenerator implements the next, return and throw methods of async generators,
// selected by mode, for the receiver gen. It returns the promise of the iterator result.
func (cx *ExecutionContext) ResumeAsyncGenerator(gen heap.Value, mode ResumeMode, v heap.Value) heap.Value {
	c := cx.newIntrinsicCapability()
	var g *generator
	if gen.IsObject() {
		g, _ = heap.ObjectExtState(heap.ValueRawObject(gen)).(*generator)
	}
	if g == nil || g.async == nil || g.async == asyncFunction {
		cx.RejectCapability(c, cx.NewError(ErrorKindType, "method called on an object that is not an async generator"))
		return c.Promise()
	}
	a := g.async
	state := asyncGeneratorStateOf(g)
	if mode != ResumeNext && state == asyncGenSuspendedStart {
		g.complete()
		state = asyncGenCompleted
	}
	if state == asyncGenCompleted {
		switch mode {
		case ResumeNext:
			cx.ResolveCapability(c, cx.CreateIterResultObject(heap.Undefined, true))
			return c.Promise()
		case ResumeThrow:
			cx.RejectCapability(c, v)
			return c.Promise()
		}
	}
	a.enqueue(asyncGeneratorRequest{
		mode:       mode,
		value:      v,
		capability: c,
		env:        cx.currentJobEnvelope(),
	})
	switch state {
	case asyncGenSuspendedStart:
		g.resumeAsync(cx, mode, v)
	case asyncGenCompleted:
		// Only a return request gets here.
		g.drainAsyncQueue(cx)
	case asyncGenSuspendedYield:
		if mode == ResumeReturn {
			// AsyncGeneratorUnwrapYieldResumption awaits the value to return.
			g.awaiting = true
			if g.tryAwait(v, reactionAwaitReturn) {
				break
			}
			mode, v = ResumeThrow, cx.takeThrown()
		}
		g.resumeAsync(cx, mode, v)
	}
	return c.Promise()
}

// asyncFromSyncIterator is the [[SyncIteratorRecord]] of an %AsyncFromSyncIteratorPrototype% object.
type asyncFromSyncIterator struct {
	iterator, next heap.Value
}

// asyncFromSyncIterator implements CreateAsyncFromSyncIterator for the iterator it and
// its next method, and returns the async iterator and its next method.
func (cx *ExecutionContext) asyncFromSyncIterator(it, next heap.Value) (heap.Value, heap.Value) {
	if heap.RealmAsyncFromSyncProto(&cx.realm.realmPart) == nil {
		cx.initAsyncFromSyncIteratorPrototype()
	}
	o := heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, heap.RealmAsyncFromSyncProto(&cx.realm.realmPart)), heap.ClassIterator, &asyncFromSyncIterator{
		iterator: it,
		next:     next,
	})
	return heap.RawObjectValue(o), cx.GetV(heap.RawObjectValue(o), cx.Key(heap.KeyNext))
}

// CreateAsyncFromSyncIterator implements CreateAsyncFromSyncIterator for the iterator it and
// its next method, and returns the async iterator and its next method.
func (cx *ExecutionContext) CreateAsyncFromSyncIterator(it, next heap.Value) (heap.Value, heap.Value) {
	return cx.asyncFromSyncIterator(it, next)
}

func (cx *ExecutionContext) thisAsyncFromSyncIterator(this heap.Value) *asyncFromSyncIterator {
	var s *asyncFromSyncIterator
	if this.IsObject() {
		s, _ = heap.ObjectExtState(heap.ValueRawObject(this)).(*asyncFromSyncIterator)
	}
	if s == nil {
		cx.ThrowTypeError("method called on an object that is not an async-from-sync iterator")
	}
	return s
}

// initAsyncFromSyncIteratorPrototype creates %AsyncFromSyncIteratorPrototype%.
func (cx *ExecutionContext) initAsyncFromSyncIteratorPrototype() {
	proto := cx.NewObject(cx.Intrinsic(heap.IntrinsicAsyncIteratorPrototype))
	heap.RealmSetAsyncFromSyncProto(&cx.realm.realmPart, proto)
	cx.Define(proto, cx.Key(heap.KeyNext), heap.RawObjectValue(cx.NewNative("next", 0, nativeAsyncFromSyncIteratorNext)), heap.FlagsHidden)
	cx.Define(proto, cx.Key(heap.KeyReturn), heap.RawObjectValue(cx.NewNative("return", 0, nativeAsyncFromSyncIteratorReturn)), heap.FlagsHidden)
	cx.Define(proto, cx.Key(heap.KeyThrow), heap.RawObjectValue(cx.NewNative("throw", 0, nativeAsyncFromSyncIteratorThrow)), heap.FlagsHidden)
}

// asyncFromSyncIteratorNext is the code of %AsyncFromSyncIteratorPrototype%.next.
func asyncFromSyncIteratorNext(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	s := cx.thisAsyncFromSyncIterator(this)
	c := cx.newIntrinsicCapability()
	var result heap.Value
	if !cx.IfAbruptRejectPromise(c, func() {
		if len(args) > 0 {
			result = cx.CallValue(s.next, s.iterator, args[0])
		} else {
			result = cx.CallValue(s.next, s.iterator)
		}
		if !result.IsObject() {
			cx.ThrowTypeError("iterator result " + cx.DisplayString(result) + " is not an object")
		}
	}) {
		return c.Promise()
	}
	return cx.asyncFromSyncIteratorContinuation(result, c, s.iterator, true)
}

// asyncFromSyncIteratorReturn is the code of %AsyncFromSyncIteratorPrototype%.return.
func asyncFromSyncIteratorReturn(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	s := cx.thisAsyncFromSyncIterator(this)
	c := cx.newIntrinsicCapability()
	var result heap.Value
	var hasReturn bool
	if !cx.IfAbruptRejectPromise(c, func() {
		m := cx.GetMethod(s.iterator, cx.Key(heap.KeyReturn))
		if m == nil {
			return
		}
		hasReturn = true
		if len(args) > 0 {
			result = cx.Call(m, s.iterator, args[0])
		} else {
			result = cx.Call(m, s.iterator)
		}
	}) {
		return c.Promise()
	}
	if !hasReturn {
		cx.ResolveCapability(c, cx.CreateIterResultObject(argAt(args, 0), true))
		return c.Promise()
	}
	if !result.IsObject() {
		cx.RejectCapability(c, cx.NewError(ErrorKindType, "iterator result "+cx.DisplayString(result)+" is not an object"))
		return c.Promise()
	}
	return cx.asyncFromSyncIteratorContinuation(result, c, s.iterator, false)
}

// asyncFromSyncIteratorThrow is the code of %AsyncFromSyncIteratorPrototype%.throw.
func asyncFromSyncIteratorThrow(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	s := cx.thisAsyncFromSyncIterator(this)
	c := cx.newIntrinsicCapability()
	var result heap.Value
	var hasThrow bool
	if !cx.IfAbruptRejectPromise(c, func() {
		m := cx.GetMethod(s.iterator, cx.Key(heap.KeyThrow))
		if m == nil {
			cx.iteratorClose(s.iterator, false)
			return
		}
		hasThrow = true
		if len(args) > 0 {
			result = cx.Call(m, s.iterator, args[0])
		} else {
			result = cx.Call(m, s.iterator)
		}
	}) {
		return c.Promise()
	}
	if !hasThrow {
		cx.RejectCapability(c, cx.NewError(ErrorKindType, "the iterator does not provide a 'throw' method"))
		return c.Promise()
	}
	if !result.IsObject() {
		cx.RejectCapability(c, cx.NewError(ErrorKindType, "iterator result "+cx.DisplayString(result)+" is not an object"))
		return c.Promise()
	}
	return cx.asyncFromSyncIteratorContinuation(result, c, s.iterator, true)
}

// asyncFromSyncIteratorContinuation implements AsyncFromSyncIteratorContinuation.
func (cx *ExecutionContext) asyncFromSyncIteratorContinuation(result heap.Value, c *PromiseCapability, it heap.Value, closeOnRejection bool) heap.Value {
	var done bool
	var value heap.Value
	if !cx.IfAbruptRejectPromise(c, func() {
		done = heap.ToBoolean(cx.GetV(result, cx.Key(heap.KeyDone)))
		value = cx.GetV(result, cx.Key(heap.KeyValue))
	}) {
		return c.Promise()
	}
	r := reactionAction{
		kind:       reactionUnwrap,
		done:       done,
		capability: c,
	}
	if !done && closeOnRejection {
		r.target = heap.ValueRawObject(it)
	}
	if !cx.protect(func() {
		cx.awaitValue(value, r)
	}) {
		e := cx.takeThrown()
		if !done && closeOnRejection {
			cx.iteratorClose(it, true)
		}
		cx.RejectCapability(c, e)
	}
	return c.Promise()
}

// Completion runs f and reports whether it completed normally. When it throws,
// the result is the exception.
func (cx *ExecutionContext) Completion(f func()) (heap.Value, bool) {
	if cx.protect(f) {
		return heap.Undefined, true
	}
	return cx.takeThrown(), false
}

// AsyncIteratorClose implements AsyncIteratorClose for a built-in async function: it closes
// the iterator it for the completion with the value v, which is a throw completion when
// thrown is set, and calls k with the resulting completion, now or in a later job.
func (cx *ExecutionContext) AsyncIteratorClose(it heap.Value, v heap.Value, thrown bool, k awaitHandler) {
	fail := func(e heap.Value) {
		if thrown {
			k(cx, v, true)
			return
		}
		k(cx, e, true)
	}
	var m *heap.Object
	if e, ok := cx.Completion(func() {
		m = cx.GetMethod(it, cx.Key(heap.KeyReturn))
	}); !ok {
		fail(e)
		return
	}
	if m == nil {
		k(cx, v, thrown)
		return
	}
	var r heap.Value
	if e, ok := cx.Completion(func() {
		r = cx.Call(m, it)
	}); !ok {
		fail(e)
		return
	}
	if e, ok := cx.Completion(func() {
		cx.Await(r, func(cx *ExecutionContext, r heap.Value, rejected bool) {
			switch {
			case thrown:
				k(cx, v, true)
			case rejected:
				k(cx, r, true)
			case !r.IsObject():
				k(cx, cx.NewError(ErrorKindType, "iterator result "+cx.DisplayString(r)+" is not an object"), true)
			default:
				k(cx, v, false)
			}
		})
	}); !ok {
		fail(e)
	}
}
