// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// DisposeHint is the hint of a disposable resource.
type DisposeHint uint8

const (
	SyncDispose DisposeHint = iota
	AsyncDispose
)

// disposableResource is a DisposableResource Record. A nil method is undefined.
type disposableResource struct {
	value  heap.Value
	hint   DisposeHint
	method *heap.Object
}

// DisposeCapability is a DisposeCapability Record.
type DisposeCapability struct {
	stack []disposableResource

	// completion and thrown are the completion of a running DisposeResources:
	// a throw completion of completion when thrown is set, and a normal one otherwise.
	completion heap.Value
	thrown     bool

	needsAwait, hasAwaited bool
}

// NewDisposeCapability implements NewDisposeCapability.
func NewDisposeCapability() *DisposeCapability {
	return &DisposeCapability{}
}

func (cx *ExecutionContext) pushDisposableResource(dc *DisposeCapability, r disposableResource) {
	limit := heap.ListLimit[disposableResource]()
	if len(dc.stack) == cap(dc.stack) || int64(len(dc.stack)) >= limit {
		dc.stack = GrowList(cx, dc.stack, limit)
	}
	dc.stack = append(dc.stack, r)
}

// AddDisposableResource implements AddDisposableResource. A nil method is not present.
func (cx *ExecutionContext) AddDisposableResource(dc *DisposeCapability, v heap.Value, hint DisposeHint, method *heap.Object) {
	if method != nil {
		if !(heap.RawObjectValue(method)).IsCallable() {
			cx.ThrowTypeError(cx.DisplayString(heap.RawObjectValue(method)) + " is not a function")
		}
		cx.pushDisposableResource(dc, disposableResource{
			value:  heap.Undefined,
			hint:   hint,
			method: method,
		})
		return
	}
	if v.IsNullish() {
		if hint == SyncDispose {
			return
		}
		cx.pushDisposableResource(dc, disposableResource{
			value: heap.Undefined,
			hint:  hint,
		})
		return
	}
	if !v.IsObject() {
		cx.ThrowTypeError(cx.DisplayString(v) + " is not an object and cannot be disposed")
	}
	method = cx.getDisposeMethod(v, hint)
	if method == nil {
		cx.ThrowTypeError(cx.DisplayString(v) + " is not disposable")
	}
	cx.pushDisposableResource(dc, disposableResource{
		value:  v,
		hint:   hint,
		method: method,
	})
}

// getDisposeMethod implements GetDisposeMethod. It returns nil for undefined.
func (cx *ExecutionContext) getDisposeMethod(v heap.Value, hint DisposeHint) *heap.Object {
	if hint == SyncDispose {
		return cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolDispose))
	}
	if m := cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolAsyncDispose)); m != nil {
		return m
	}
	m := cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolDispose))
	if m == nil {
		return nil
	}
	return cx.NewNativeWithState("", 0, nativeAsyncDisposeFunction, m)
}

// asyncDisposeFunction is the code of the functions that GetDisposeMethod makes for a synchronous
// dispose method. Their state is the method, a *heap.Object.
func asyncDisposeFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	m := cx.ActiveNativeState().(*heap.Object)
	c := cx.newIntrinsicCapability()
	if e, ok := cx.Completion(func() {
		cx.Call(m, this)
	}); !ok {
		cx.RejectCapability(c, e)
		return heap.RawObjectValue(c.promise)
	}
	cx.ResolveCapability(c, heap.Undefined)
	return heap.RawObjectValue(c.promise)
}

// beginDispose starts DisposeResources on dc for the completion v, which is a throw
// completion when thrown is set.
func (dc *DisposeCapability) beginDispose(v heap.Value, thrown bool) {
	dc.completion = v
	dc.thrown = thrown
	dc.needsAwait = false
	dc.hasAwaited = false
}

// disposeStep continues DisposeResources on dc until it has to await. It reports the value
// to await and true, or false when every resource is disposed.
func (cx *ExecutionContext) disposeStep(dc *DisposeCapability) (heap.Value, bool) {
	for len(dc.stack) > 0 {
		cx.PollStep()
		r := dc.stack[len(dc.stack)-1]
		if r.hint == SyncDispose && dc.needsAwait && !dc.hasAwaited {
			dc.needsAwait = false
			dc.stack = poll.ShrinkSlice(cx, dc.stack, 64)
			return heap.Undefined, true
		}
		dc.stack = heap.WithoutLast(dc.stack)
		if r.method == nil {
			dc.needsAwait = true
			continue
		}
		var result heap.Value
		if e, ok := cx.Completion(func() {
			result = cx.Call(r.method, r.value)
		}); !ok {
			cx.disposeError(dc, e)
			continue
		}
		if r.hint == AsyncDispose {
			dc.hasAwaited = true
			dc.stack = poll.ShrinkSlice(cx, dc.stack, 64)
			return result, true
		}
	}
	dc.stack = nil
	if dc.needsAwait && !dc.hasAwaited {
		dc.needsAwait = false
		return heap.Undefined, true
	}
	return heap.Undefined, false
}

// disposeError records that disposing a resource of dc threw e.
func (cx *ExecutionContext) disposeError(dc *DisposeCapability, e heap.Value) {
	if !dc.thrown {
		dc.completion = e
		dc.thrown = true
		return
	}
	s := cx.NewErrorObject(cx.Intrinsic(ErrorPrototypeIntrinsic(ErrorKindSuppressed)))
	cx.Define(s, cx.Key(heap.KeyError), e, heap.FlagsHidden)
	suppressed, _ := unpackException(dc.completion)
	cx.Define(s, cx.Key(heap.KeySuppressed), suppressed, heap.FlagsHidden)
	heap.ObjectSetExtState(s, cx.newErrorData(s, "", 0, len(cx.frames), len(cx.natives)))
	dc.completion = heap.RawObjectValue(s)
}

// endDispose ends DisposeResources on dc and returns its completion.
func (dc *DisposeCapability) endDispose() (heap.Value, bool) {
	v, thrown := dc.completion, dc.thrown
	dc.completion = heap.Undefined
	return v, thrown
}

// DisposeResources implements DisposeResources for a built-in function, for the completion v,
// which is a throw completion when thrown is set. k receives the resulting completion, now or,
// when a disposal awaits, in a later job.
func (cx *ExecutionContext) DisposeResources(dc *DisposeCapability, v heap.Value, thrown bool, k awaitHandler) {
	dc.beginDispose(v, thrown)
	cx.continueDispose(dc, k)
}

func (cx *ExecutionContext) continueDispose(dc *DisposeCapability, k awaitHandler) {
	for {
		cx.PollStep()
		v, await := cx.disposeStep(dc)
		if !await {
			v, thrown := dc.endDispose()
			k(cx, v, thrown)
			return
		}
		e, ok := cx.Completion(func() {
			cx.Await(v, func(cx *ExecutionContext, v heap.Value, rejected bool) {
				if rejected {
					cx.disposeError(dc, v)
				}
				cx.continueDispose(dc, k)
			})
		})
		if ok {
			return
		}
		cx.disposeError(dc, e)
	}
}

// addDisposableOp adds v with hint to the dispose capability that the register value d holds,
// creating it when d is undefined, and returns the new register value.
func (cx *ExecutionContext) addDisposableOp(v, d heap.Value, hint DisposeHint) heap.Value {
	if d.IsUndefined() {
		d = heap.RawObjectValue(heap.NewObjectWithState(nil, heap.ClassObject, NewDisposeCapability()))
	}
	cx.AddDisposableResource(heap.ObjectExtState(heap.ValueRawObject(d)).(*DisposeCapability), v, hint, nil)
	return d
}

// beginDisposeOp starts DisposeResources on the dispose capability that the register value d
// holds, if any, for the completion v of the kind k, which is a throw when it is 1.
// A generator that is being closed has a return completion.
func beginDisposeOp(d, v, k heap.Value) {
	if d.IsUndefined() {
		return
	}
	heap.ObjectExtState(heap.ValueRawObject(d)).(*DisposeCapability).beginDispose(v, k.IsNumber() && k.Number() == 1 && heap.ValueRawObject(v) != closeSignal)
}

// disposeStepOp is disposeStep on the dispose capability that the register value d holds, if any.
func (cx *ExecutionContext) disposeStepOp(d heap.Value) (heap.Value, bool) {
	if d.IsUndefined() {
		return heap.Undefined, false
	}
	return cx.disposeStep(heap.ObjectExtState(heap.ValueRawObject(d)).(*DisposeCapability))
}

// endDisposeOp is endDispose on the dispose capability that the register value d holds.
// It reports false when d holds none.
func endDisposeOp(d heap.Value) (heap.Value, bool) {
	if d.IsUndefined() {
		return heap.Undefined, false
	}
	return heap.ObjectExtState(heap.ValueRawObject(d)).(*DisposeCapability).endDispose()
}
