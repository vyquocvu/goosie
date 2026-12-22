// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// getIterator implements GetIterator and returns the iterator and its next method.
func (cx *ExecutionContext) getIterator(v heap.Value, async bool) (it, next heap.Value) {
	var m *heap.Object
	if async {
		m = cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolAsyncIterator))
		if m == nil {
			sync, syncNext := cx.getIterator(v, false)
			return cx.asyncFromSyncIterator(sync, syncNext)
		}
	} else {
		m = cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolIterator))
	}
	if m == nil {
		cx.ThrowTypeError(cx.DisplayString(v) + " is not iterable")
	}
	return cx.iteratorRecord(cx.Call(m, v))
}

// GetIterator implements GetIterator for a sync iterator and returns the iterator and its next method.
func (cx *ExecutionContext) GetIterator(v heap.Value) (it, next heap.Value) {
	return cx.getIterator(v, false)
}

// GetIteratorFromMethod returns the iterator and next method obtained by calling method on v.
func (cx *ExecutionContext) GetIteratorFromMethod(v heap.Value, method *heap.Object) (it, next heap.Value) {
	return cx.iteratorRecord(cx.Call(method, v))
}

// GetIteratorFlattenable returns an iterator and its next method, accepting strings when iterateStrings is set.
func (cx *ExecutionContext) GetIteratorFlattenable(v heap.Value, iterateStrings bool) (it, next heap.Value) {
	if !v.IsObject() && (!iterateStrings || !v.IsString()) {
		cx.ThrowTypeError(cx.DisplayString(v) + " is not an iterator or an iterable object")
	}
	it = v
	if m := cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolIterator)); m != nil {
		it = cx.Call(m, v)
	}
	return cx.iteratorRecord(it)
}

func (cx *ExecutionContext) iteratorRecord(it heap.Value) (heap.Value, heap.Value) {
	if !it.IsObject() {
		cx.ThrowTypeError("result of the Symbol.iterator method is not an object")
	}
	return it, cx.GetV(it, cx.Key(heap.KeyNext))
}

// releasableIteratorState is the state of a built-in iterator that clears its references once
// exhausted while keeping its concrete state value attached to the iterator object for brand
// checks.
type releasableIteratorState interface {
	Release()
}

// iteratorStepStatus reports the outcome of an [iteratorStepFunc] call.
type iteratorStepStatus uint8

const (
	// iteratorStepDeclined reports that the fast step does not apply and the caller must invoke
	// the iterator's next method instead.
	iteratorStepDeclined iteratorStepStatus = iota
	// iteratorStepYielded reports that the step produced a value.
	iteratorStepYielded
	// iteratorStepDone reports that the iterator is exhausted.
	iteratorStepDone
)

// iteratorStepFunc is the fast step of a built-in iterator's next method, without the iterator
// result. It returns the yielded value with [iteratorStepYielded], [iteratorStepDone] when
// exhausted, or [iteratorStepDeclined] without advancing when the caller must fall back to the
// native next call. A framedStep in [nativeFast] must not return [iteratorStepDeclined].
type iteratorStepFunc func(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus)

// iteratorPairStepFunc advances an entries iterator that yields pairs in its creation realm.
// It must decline incompatible state without advancing, and must neither throw nor run JavaScript.
type iteratorPairStepFunc func(state any) (a, b heap.Value, st quiet.PairStep)

// iteratorYieldRealm identifies where a built-in iterator creates a yielded result.
type iteratorYieldRealm uint8

const (
	// IteratorMethodRealm is the realm of the next method.
	IteratorMethodRealm iteratorYieldRealm = iota

	// IteratorClosureRealm is the creation realm of an iterator produced by CreateIteratorFromClosure.
	IteratorClosureRealm
)

// NewArrayIterator returns an array iterator over the array-like object o.
func (cx *ExecutionContext) NewArrayIterator(o *heap.Object, kind quiet.IterationKind) *heap.Object {
	return cx.newArrayIterator(o, kind, 0)
}

func (cx *ExecutionContext) newArrayIterator(o *heap.Object, kind quiet.IterationKind, nextIndex int64) *heap.Object {
	return cx.NewIteratorObject(cx.Intrinsic(heap.IntrinsicArrayIteratorPrototype), quiet.NewArrayIterator(o, nextIndex, kind))
}

var _ releasableIteratorState = (*quiet.ArrayIterator)(nil)

// nativeArrayIteratorNext is the next method of array iterators.
var nativeArrayIteratorNext = registerNative(arrayIteratorNext, &nativeFast{
	step:       arrayIteratorFastStep,
	arrayIndex: arrayIteratorIndex,
	contract: ShortcutContract{
		Frame: frameRecorded,
		Pace:  PacePolled,
	},
})

// NewArrayIteratorNext returns the next method of array iterators.
func (cx *ExecutionContext) NewArrayIteratorNext() *heap.Object {
	return cx.NewNative("next", 0, nativeArrayIteratorNext)
}

// arrayIteratorNext is the code of the next method of array iterators.
func arrayIteratorNext(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	it, _ := heap.IteratorState(this).(*quiet.ArrayIterator)
	key, value, st := it.StepPlain(cx.Quiet())
	if st == quiet.PairDeclined {
		key, value, st = arrayIteratorStep(it, cx)
	}
	if st != quiet.PairYielded {
		it.Release()
		return cx.CreateIterResultObject(heap.Undefined, true)
	}
	return cx.CreateIterResultObject(it.Result(cx.Quiet(), key, value), false)
}

// arrayIteratorFastStep is the step of the next method of array iterators of the running realm.
func arrayIteratorFastStep(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus) {
	it, _ := heap.IteratorState(this).(*quiet.ArrayIterator)
	key, value, st := it.StepPlain(cx.Quiet())
	if st == quiet.PairDeclined {
		cx.pushNative(cx.Intrinsic(heap.IntrinsicArrayIteratorPrototypeNext), this, nil)
		key, value, st = arrayIteratorStep(it, cx)
		cx.popNative()
	}
	if st != quiet.PairYielded {
		it.Release()
		return heap.Undefined, iteratorStepDone
	}
	return it.Result(cx.Quiet(), key, value), iteratorStepYielded
}

// arrayIteratorIndex reads the element i of o for the next method of array iterators of the running
// realm.
func arrayIteratorIndex(cx *ExecutionContext, o *heap.Object, i uint32) heap.Value {
	// Only the receiver's type name is visible on a native frame. The
	// unmaterialized iterator inherits that name from its prototype.
	proto := cx.Intrinsic(heap.IntrinsicArrayIteratorPrototype)
	cx.pushNative(cx.Intrinsic(heap.IntrinsicArrayIteratorPrototypeNext), heap.RawObjectValue(proto), nil)
	cx.Poll()
	v := cx.Index(heap.RawObjectValue(o), i)
	cx.popNative()
	return v
}

func (cx *ExecutionContext) arrayIteratorPairStep(it, next heap.Value) (heap.Value, heap.Value, quiet.PairStep) {
	state, _ := heap.IteratorState(it).(*quiet.ArrayIterator)
	if state == nil || state.Kind() != quiet.IterateEntries {
		return heap.Undefined, heap.Undefined, quiet.PairDeclined
	}
	key, value, st := state.StepPlain(cx.Quiet())
	if st == quiet.PairDeclined {
		cx.pushNative(heap.ValueRawObject(next), it, nil)
		key, value, st = arrayIteratorStep(state, cx)
		cx.popNative()
	}
	if st == quiet.PairDone {
		state.Release()
	}
	return key, value, st
}

// arrayIteratorStep advances the iterator.
func arrayIteratorStep(it *quiet.ArrayIterator, cx *ExecutionContext) (key, value heap.Value, st quiet.PairStep) {
	if it == nil {
		cx.ThrowTypeError("next method called on an object that is not an array iterator")
	}
	o := it.Object()
	if o == nil {
		return heap.Undefined, heap.Undefined, quiet.PairDone
	}
	// Reading length can call next on this iterator again.
	i := it.NextIndex()
	var length int64
	if heap.ObjectClass(o) == heap.ClassTypedArray {
		n, ok := heap.ObjectExtState(o).(*heap.TypedArray).Length()
		if !ok {
			cx.ThrowTypeError("cannot iterate a detached or out of bounds typed array")
		}
		length = int64(n)
	} else {
		length = cx.LengthOfArrayLike(o)
	}
	if i >= length {
		it.Release()
		return heap.Undefined, heap.Undefined, quiet.PairDone
	}
	key = heap.Number(float64(i))
	it.SetNextIndex(i + 1)
	if it.Kind() == quiet.IterateKeys {
		return key, heap.Undefined, quiet.PairYielded
	}
	if e, ok := heap.ObjectElementAt(o, uint32(i)); ok && i <= heap.MaxArrayIndex {
		value = e
		cx.PollAt(i)
		return key, value, quiet.PairYielded
	}
	cx.Poll()
	return key, cx.Get(o, cx.ToPropertyKey(key)), quiet.PairYielded
}

// Outcomes of iterNext.
const (
	iterValue = iota
	iterDone
	iterFailed
)

// iterNext calls the next method next of the iterator it, as for-of and destructuring do.
// It returns the value with iterValue, or iterDone when the iterator is done. When the result
// is not an object or reading it throws, it returns iterFailed with the exception pending:
// the iterator then counts as finished. An exception that next throws propagates.
//
// The next methods of the built-in iterators and of generators run without creating
// the iterator result, whose reading would have no observable effect.
func (cx *ExecutionContext) iterNext(it, next heap.Value) (heap.Value, int) {
	f := heap.ValueRawObject(next)
	if f != nil && heap.ObjectFn(f) != nil && cx.hasIteratorFast(heap.ObjectFn(f)) {
		if fast := nativeFastOf(heap.ObjectFn(f).Info().Native()); fast.step != nil {
			if heap.PollerInterrupted(&cx.space.Poller) {
				cx.Poll()
			}
			v, st := fast.step(cx, it)
			switch st {
			case iteratorStepYielded:
				return v, iterValue
			case iteratorStepDone:
				return heap.Undefined, iterDone
			}
		} else if fast.framedStep != nil {
			v, st := cx.stepFramed(f, fast.framedStep, it)
			if st != iteratorStepYielded {
				return heap.Undefined, iterDone
			}
			return v, iterValue
		}
	}
	var r heap.Value
	switch {
	case f != nil && f == heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicGeneratorPrototypeNext) && isSyncGenerator(it):
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		g := heap.ObjectExtState(heap.ValueRawObject(it)).(*generator)
		cx.pushNative(f, it, nil)
		v, done := g.resume(cx, ResumeNext, heap.Undefined)
		cx.popNative()
		if done {
			return heap.Undefined, iterDone
		}
		if !g.delegating {
			return v, iterValue
		}
		// yield* passes the result object of the inner iterator through.
		r = v
	default:
		r = cx.CallValue(next, it)
	}
	var v heap.Value
	var done bool
	if !cx.protect(func() {
		if !r.IsObject() {
			cx.ThrowTypeError("iterator result " + cx.DisplayString(r) + " is not an object")
		}
		done = heap.ToBoolean(cx.GetV(r, cx.Key(heap.KeyDone)))
		if !done {
			v = cx.GetV(r, cx.Key(heap.KeyValue))
		}
	}) {
		return heap.Undefined, iterFailed
	}
	if done {
		return heap.Undefined, iterDone
	}
	return v, iterValue
}

// stepFramed steps the iterator it with step in the frame of its next method next.
func (cx *ExecutionContext) stepFramed(next *heap.Object, step iteratorStepFunc, it heap.Value) (heap.Value, iteratorStepStatus) {
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	cx.pushNative(next, it, nil)
	v, st := step(cx, it)
	cx.popNative()
	return v, st
}

// IteratorStepValue implements IteratorStepValue for the iterator it and its next method next:
// it returns the next value, or reports false when the iterator is done.
func (cx *ExecutionContext) IteratorStepValue(it, next heap.Value) (heap.Value, bool) {
	return cx.iteratorStep(it, next)
}

// IteratorStep implements IteratorStep for the iterator it and its next method next,
// without the result: it reports false when the iterator is done.
func (cx *ExecutionContext) IteratorStep(it, next heap.Value) bool {
	if f := heap.ValueRawObject(next); f != nil && heap.ObjectFn(f) != nil && cx.hasIteratorFast(heap.ObjectFn(f)) {
		if fast := nativeFastOf(heap.ObjectFn(f).Info().Native()); fast.step != nil {
			if heap.PollerInterrupted(&cx.space.Poller) {
				cx.Poll()
			}
			switch _, st := fast.step(cx, it); st {
			case iteratorStepYielded:
				return true
			case iteratorStepDone:
				return false
			}
		} else if fast.framedStep != nil {
			_, st := cx.stepFramed(f, fast.framedStep, it)
			return st == iteratorStepYielded
		}
	}
	r := cx.CallValue(next, it)
	if !r.IsObject() {
		cx.ThrowTypeError("iterator result " + cx.DisplayString(r) + " is not an object")
	}
	return !heap.ToBoolean(cx.GetV(r, cx.Key(heap.KeyDone)))
}

// iteratorStep calls next and returns the value of the result, or false when the iterator is done.
func (cx *ExecutionContext) iteratorStep(it, next heap.Value) (heap.Value, bool) {
	v, st := cx.iterNext(it, next)
	if st == iterFailed {
		panic(errThrow)
	}
	return v, st == iterValue
}

// iteratorRest collects the remaining values of an iterator record or indexed array cursor.
func (cx *ExecutionContext) iteratorRest(it, next heap.Value) *heap.Object {
	if it.IsNumber() {
		o, from := heap.ValueRawObject(next), uint32(it.Number())
		if a, ok := heap.RealmNewArraySlice(cx.realmPart, o, from); ok {
			return a
		}
		a := cx.NewArray(nil)
		for j := from; j < heap.ObjectLength(o); j++ {
			v, ok := heap.ObjectElementAt(o, j)
			if !ok {
				v = cx.plainArrayIteratorIndex(o, j)
			}
			cx.arrayAppend(a, v, heap.Undefined)
			cx.PollStep()
		}
		return a
	}

	a := cx.NewArray(nil)
	if !it.IsUndefined() {
		for {
			v, ok := cx.iteratorStep(it, next)
			if !ok {
				break
			}
			cx.arrayAppend(a, v, it)
			cx.PollStep()
		}
	}
	return a
}

// iteratorClose implements IteratorClose. With pending set, an exception is already
// being propagated and the errors of closing are dropped.
func (cx *ExecutionContext) iteratorClose(it heap.Value, pending bool) {
	if pending {
		saved, site := cx.thrown, cx.thrownAt
		cx.protect(func() {
			if m := cx.GetMethod(it, cx.Key(heap.KeyReturn)); m != nil {
				cx.Call(m, it)
			}
		})
		cx.thrown, cx.thrownAt = saved, site
		return
	}
	m := cx.GetMethod(it, cx.Key(heap.KeyReturn))
	if m == nil {
		return
	}
	if r := cx.Call(m, it); !r.IsObject() {
		cx.ThrowTypeError("iterator result " + cx.DisplayString(r) + " is not an object")
	}
}

// IteratorClose implements IteratorClose for a normal completion.
func (cx *ExecutionContext) IteratorClose(it heap.Value) {
	cx.iteratorClose(it, false)
}

// IteratorCloseAll implements IteratorCloseAll for a normal completion:
// it closes the iterators its in reverse order, skipping undefined entries.
func (cx *ExecutionContext) IteratorCloseAll(its []heap.Value) {
	cx.iteratorCloseAll(its, false)
}

// IfAbruptCloseIterator implements IfAbruptCloseIterator for what f does: when f throws,
// it closes the iterator it, ignoring any error of closing, and throws the exception again.
func (cx *ExecutionContext) IfAbruptCloseIterator(it heap.Value, f func()) {
	if cx.protect(f) {
		return
	}
	cx.iteratorClose(it, true)
	panic(errThrow)
}

// IfAbruptCloseIterators implements IfAbruptCloseIterators for what f does: when f throws,
// it closes the iterators its in reverse order, skipping undefined entries, and rethrows
// the original exception.
func (cx *ExecutionContext) IfAbruptCloseIterators(its []heap.Value, f func()) {
	if cx.protect(f) {
		return
	}
	cx.iteratorCloseAll(its, true)
}

func (cx *ExecutionContext) iteratorCloseAll(its []heap.Value, pending bool) {
	for _, it := range slices.Backward(its) {
		cx.PollStep()
		if it.IsUndefined() {
			continue
		}
		if pending {
			cx.iteratorClose(it, true)
		} else {
			pending = !cx.protect(func() {
				cx.iteratorClose(it, false)
			})
		}
	}
	if pending {
		panic(errThrow)
	}
}

// closePlainArrayIterator materializes an array iterator at nextIndex if looking up return
// can expose it to JavaScript.
func (cx *ExecutionContext) closePlainArrayIterator(o *heap.Object, nextIndex uint32, pending bool) {
	if heap.RealmArrayIterFastNoReturn(&cx.realm.realmPart, heap.SpaceProtoEpoch(cx.space)) {
		if validateExec {
			heap.RealmCheckNoIteratorReturn(cx.realmPart)
		}
		return
	}
	if heap.SpaceNoArrayIteratorReturn(cx.space, cx.Intrinsic(heap.IntrinsicArrayIteratorPrototype)) {
		return
	}
	it := cx.newArrayIterator(o, quiet.IterateValues, int64(nextIndex))
	cx.iteratorClose(heap.RawObjectValue(it), pending)
}

// Iterate calls f for every value that iterating v yields. When f returns false,
// the iteration stops and the iterator is closed.
func (cx *ExecutionContext) Iterate(v heap.Value, f func(heap.Value) bool) {
	if !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindArray && heap.RealmArrayIterationPlain(cx.realmPart, heap.ValueRawObject(v)) {
		cx.iteratePlainArray(heap.ValueRawObject(v), f)
		return
	}
	it, next := cx.getIterator(v, false)
	cx.IterateRecord(it, next, f)
}

// IterateFromMethod is [ExecutionContext.Iterate] for the iterator that GetIteratorFromMethod(v, method)
// returns.
func (cx *ExecutionContext) IterateFromMethod(v heap.Value, method *heap.Object, f func(heap.Value) bool) {
	if method == cx.Intrinsic(heap.IntrinsicArrayPrototypeValues) && !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindArray && heap.RealmArrayIterationPlain(cx.realmPart, heap.ValueRawObject(v)) {
		cx.iteratePlainArray(heap.ValueRawObject(v), f)
		return
	}
	it := cx.Call(method, v)
	if !it.IsObject() {
		cx.ThrowTypeError("result of the Symbol.iterator method is not an object")
	}
	cx.IterateRecord(it, cx.GetV(it, cx.Key(heap.KeyNext)), f)
}

// iteratePlainArray iterates o by index with the original array values and next methods.
func (cx *ExecutionContext) iteratePlainArray(o *heap.Object, f func(heap.Value) bool) {
	var nextIndex uint32
	cx.iterate(func() (heap.Value, bool) {
		i := nextIndex
		if i >= heap.ObjectLength(o) {
			return heap.Undefined, false
		}
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		nextIndex++
		if e, ok := heap.ObjectElementAt(o, i); ok {
			return e, true
		}
		return cx.plainArrayIteratorIndex(o, i), true
	}, func(pending bool) {
		cx.closePlainArrayIterator(o, nextIndex, pending)
	}, f)
}

// plainArrayIteratorIndex reads an element outside dense storage with the native next frame
// that a getter or proxy can observe.
func (cx *ExecutionContext) plainArrayIteratorIndex(o *heap.Object, i uint32) heap.Value {
	if !heap.ObjectIsSparse(o) && heap.ObjectHolesAreAbsent(o) {
		return heap.Undefined
	}
	// ArrayIterationPlain proved this method was selected when iteration started.
	next := cx.Intrinsic(heap.IntrinsicArrayIteratorPrototypeNext)
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	return nativeFastOf(heap.ObjectFn(next).Info().Native()).arrayIndex(cx, o, i)
}

// IterateRecord is [ExecutionContext.Iterate] for the iterator record of the iterator it and its next method
// next.
func (cx *ExecutionContext) IterateRecord(it, next heap.Value, f func(heap.Value) bool) {
	cx.iterate(func() (heap.Value, bool) {
		return cx.iteratorStep(it, next)
	}, func(pending bool) {
		cx.iteratorClose(it, pending)
	}, f)
}

func (cx *ExecutionContext) iterate(step func() (heap.Value, bool), closeIterator func(pending bool), f func(heap.Value) bool) {
	// Only a callback that stops or throws closes the iterator.
	var closeNeeded bool
	ok := cx.protect(func() {
		for {
			e, ok := step()
			if !ok {
				return
			}
			closeNeeded = true
			if !f(e) {
				return
			}
			closeNeeded = false
		}
	})
	if closeNeeded {
		closeIterator(!ok)
	}
	if !ok {
		panic(errThrow)
	}
}

// spreadArgs returns an array of the values that iterating v yields, for a spread call that
// copies them before running any JavaScript. The array is v itself when iterating v reads its
// elements without running JavaScript.
func (cx *ExecutionContext) spreadArgs(v heap.Value) *heap.Object {
	if s := heap.ValueRawObject(v); s != nil && heap.ObjectKind(s) == heap.KindArray && heap.RealmArrayIterationPlain(cx.realmPart, s) {
		if heap.ObjectElementsPlain(s) && heap.ObjectElemCount(s) <= MaxCallArgs {
			return s
		}
	}
	o := cx.NewArray(nil)
	cx.appendIterable(o, v, MaxCallArgs)
	return o
}

// stringIterationPlain reports whether %String.prototype%[@@iterator] and
// %StringIteratorPrototype%.next are the original intrinsic functions.
func (cx *ExecutionContext) stringIterationPlain() bool {
	strProto := cx.Intrinsic(heap.IntrinsicStringPrototype)
	iterOrig := cx.Intrinsic(heap.IntrinsicStringPrototypeIterator)
	if strProto == nil || iterOrig == nil {
		return false
	}
	iter := heap.RealmLookupDataSlot(cx.realmPart, strProto, cx.WellKnownSymbol(heap.SymbolIterator))
	if iter.Holder() == nil || heap.ValueRawObject(iter.Value()) != iterOrig {
		return false
	}
	iterProto := cx.Intrinsic(heap.IntrinsicStringIteratorPrototype)
	nextOrig := cx.Intrinsic(heap.IntrinsicStringIteratorPrototypeNext)
	if iterProto == nil || nextOrig == nil {
		return false
	}
	next := heap.RealmLookupDataSlot(cx.realmPart, iterProto, cx.Key(heap.KeyNext))
	return next.Holder() != nil && heap.ValueRawObject(next.Value()) == nextOrig
}

// arrayAppend defines v at the next index of the array o that an array literal, a spread or a
// rest element builds, whose length is the number of its elements.
func (cx *ExecutionContext) arrayAppend(o *heap.Object, v, closeIt heap.Value) {
	if heap.ObjectPushElement(o, v) {
		return
	}
	appendSlow := func() {
		if heap.ObjectLength(o) <= heap.MaxArrayIndex {
			// The elements do not fit in boxed heap.
			cx.ThrowRangeError("invalid array length")
		}
		// The length stays the largest array length, and the next indices become string keys. Only
		// the earlier calls add properties to o, so their number counts the indices past the length.
		next := int64(heap.MaxArrayIndex+1) + int64(heap.ObjectShape(o).Count())
		if next >= 1<<53-1 {
			cx.ThrowTypeError("too many array elements")
		}
		cx.CreateDataPropertyOrThrow(o, heap.NamedKey(cx.Intern(numconv.NumberToString(float64(next)))), v)
	}
	if !closeIt.IsUndefined() {
		cx.IfAbruptCloseIterator(closeIt, appendSlow)
		return
	}
	appendSlow()
}

// arrayHole adds a hole at the next index of the array o that an array literal builds.
func (cx *ExecutionContext) arrayHole(o *heap.Object) {
	if !heap.ObjectPushElement(o, heap.Hole) {
		cx.ThrowRangeError("invalid array length")
	}
}

// appendIterable appends the values that iterating v yields to the array o.
// When limit >= 0, it throws a RangeError if the resulting length would exceed limit.
func (cx *ExecutionContext) appendIterable(o *heap.Object, v heap.Value, limit int) {
	if s := heap.ValueRawObject(v); s != nil && heap.ObjectKind(s) == heap.KindArray {
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		plain := heap.RealmArrayIterationPlain(cx.realmPart, s)
		if limit >= 0 && plain && (heap.ObjectElementsPlain(s) || (!heap.ObjectIsSparse(s) && heap.ObjectHolesAreAbsent(s))) &&
			int64(heap.ObjectElemCount(o))+int64(heap.ObjectLength(s)) > int64(limit) {
			if heap.RealmArrayIterFastNoReturn(&cx.realm.realmPart, heap.SpaceProtoEpoch(cx.space)) || heap.SpaceNoArrayIteratorReturn(cx.space, cx.Intrinsic(heap.IntrinsicArrayIteratorPrototype)) {
				cx.ThrowRangeError("too many arguments")
			}
		} else if limit < 0 || int64(heap.ObjectElemCount(o))+int64(heap.ObjectElemCount(s)) <= int64(limit) {
			if plain && heap.ObjectKind(o) == heap.KindArray && heap.ObjectAllowsDirectElementChanges(o) && cx.Quiet().AppendElementsOf(o, int64(heap.ObjectLength(o)), s) {
				return
			}
			heap.RealmReserveElementsForIteration(cx.realmPart, o, s)
		}
	} else if v.IsString() && heap.ObjectKind(o) == heap.KindArray && heap.ObjectAllowsDirectElementChanges(o) && cx.stringIterationPlain() {
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		isASCII := v.IsASCII()
		unitLen := v.StringLength()
		if limit >= 0 && int64(heap.ObjectElemCount(o))+int64(unitLen) > int64(limit) {
			if (isASCII || int64(heap.ObjectElemCount(o))+(int64(unitLen)+1)/2 > int64(limit)) &&
				heap.SpaceNoArrayIteratorReturn(cx.space, cx.Intrinsic(heap.IntrinsicStringIteratorPrototype)) {
				cx.ThrowRangeError("too many arguments")
			}
		} else if int64(heap.ObjectLength(o))+int64(unitLen) <= heap.MaxArrayIndex+1 && cx.Quiet().AppendStringElements(o, v) {
			return
		}
	}
	cx.Iterate(v, func(e heap.Value) bool {
		if limit >= 0 && heap.ObjectElemCount(o) >= limit {
			cx.ThrowRangeError("too many arguments")
		}
		cx.arrayAppend(o, e, heap.Undefined)
		return true
	})
}

// forIn is a for-in iterator object together with the state of its loop, so that creating
// one is a single allocation.
type forIn struct {
	propertyObject

	// obj is the object whose keys come next, or nil when the loop is done.
	obj *heap.Object

	// ahead is the object last found on the prototype chain whose keys the loop might visit: obj or
	// an object after it. The objects between them only hide keys. It is nil before the first search.
	ahead *heap.Object

	// The keys of obj that are left are the indices from index on that are below indices,
	// which are elements of the receiver, followed by keys[pos:].
	index, indices uint32
	keys           []heap.PropKey
	pos            int

	// visited is nil while obj is the receiver. The keys visited on the receiver are its keys
	// above and the key length if length is set, less those in missing, which the receiver no
	// longer had when they came up, in this order.
	//
	// Once obj is a prototype, the visited keys are those in visited and the indices below
	// receiverIndices less those in missing, which holds only such indices.
	visited         map[heap.PropKey]struct{}
	length          bool
	receiverIndices uint32
	missing         []heap.PropKey
}

// newForIn returns the iterator of a for-in loop over v.
func (cx *ExecutionContext) newForIn(v heap.Value) heap.Value {
	it := &forIn{}
	o := it.InitWithState(nil, heap.ClassForIn, it)
	if !v.IsNullish() {
		it.obj = cx.ToObject(v)
		it.indices, it.length, it.keys = cx.forInOwnKeys(it.obj)
	}
	return heap.RawObjectValue(o)
}

// forInOwnKeys returns the own property keys of the receiver o of a for-in loop in the order of
// [ExecutionContext.OwnKeys], where symbols may be left out: the indices below indices, then the key length
// if length is set, then keys.
func (cx *ExecutionContext) forInOwnKeys(o *heap.Object) (indices uint32, length bool, keys []heap.PropKey) {
	if heap.ObjectClass(o) == heap.ClassProxy || heap.ObjectClass(o) == heap.ClassModuleNamespace {
		return 0, false, cx.OwnKeys(o)
	}
	if heap.ObjectIsExotic(o) {
		cx.resolve(o)
	}
	// The own keys of any other object are its elements, the length of an array, and the
	// keys of its shape.
	if !heap.ObjectIsPlainForInTarget(o) || int64(heap.ObjectElemCount(o))+int64(heap.ObjectShape(o).Count()) > heap.MaxValueSliceLen() {
		return 0, false, cx.OwnKeys(o)
	}
	return uint32(heap.ObjectElemCount(o)), heap.ObjectKind(o) == heap.KindArray, heap.ObjectShape(o).StringKeys()
}

// forInNext returns the next key of the for-in iterator o.
func (cx *ExecutionContext) forInNext(o *heap.Object) (heap.Value, bool) {
	it := heap.ObjectExtState(o).(*forIn)
	for it.obj != nil {
		for it.index < it.indices {
			i := it.index
			it.index++
			if obj := it.obj; heap.ObjectHasElementAt(obj, i) {
				return cx.indexString(i), true
			}
			cx.PollAt(int64(i))
			k := heap.IndexKey(i)
			d, ok := cx.GetOwnProperty(it.obj, k)
			if !ok {
				it.missing = cx.appendKey(it.missing, k)
				continue
			}
			if d.Enumerable() {
				return cx.indexString(i), true
			}
		}
		// The post statement runs only after a key that does not come up.
		for ; it.pos < len(it.keys); cx.PollAt(int64(it.pos)) {
			k := it.keys[it.pos]
			it.pos++
			if k.IsSymbol() {
				continue
			}
			if it.visited != nil && it.hasVisited(k) {
				continue
			}
			// A property that was deleted in the meantime is skipped, and one that is not
			// enumerable still hides the properties of the same name further up.
			d, ok := cx.getOwnPropertyAttrs(it.obj, k)
			if !ok {
				if it.visited == nil {
					it.missing = cx.appendKey(it.missing, k)
				}
				continue
			}
			if it.visited != nil {
				it.visited[k] = struct{}{}
			}
			if !d.enumerable {
				continue
			}
			return cx.KeyValue(k), true
		}
		cx.forInNextObject(it)
	}
	return heap.Undefined, false
}

func (it *forIn) finish() {
	it.obj = nil
	it.ahead = nil
	it.keys = nil
	it.visited = nil
	it.missing = nil
	it.index, it.indices, it.pos = 0, 0, 0
}

// forInNextObject moves the for-in iterator it from the object whose keys it visited to the
// prototype of that object.
func (cx *ExecutionContext) forInNextObject(it *forIn) {
	proto := cx.ProtoOf(it.obj)
	if proto == nil {
		it.finish()
		return
	}
	if it.ahead == nil || it.ahead == it.obj {
		for {
			epoch := heap.SpaceProtoEpoch(cx.space)
			it.ahead = cx.forInAhead(proto)
			if heap.SpaceProtoEpoch(cx.space) == epoch {
				if it.ahead == nil {
					it.finish()
					return
				}
				break
			}
			cx.PollStep()
		}
	} else {
		cx.PollStep()
	}
	if it.visited == nil {
		cx.forInVisitReceiver(it)
	}
	it.obj = proto
	it.index, it.indices = 0, 0
	it.keys = cx.OwnKeys(proto)
	it.pos = 0
}

// forInAhead returns the first of o and its prototypes whose keys a for-in loop might visit. When
// it returns nil, visiting the keys of those objects would have no observable effect.
func (cx *ExecutionContext) forInAhead(o *heap.Object) *heap.Object {
	for ; o != nil; o = heap.ObjectShape(o).Proto() {
		cx.PollStep()
		if heap.ObjectClass(o) == heap.ClassProxy || heap.ObjectClass(o) == heap.ClassModuleNamespace {
			return o
		}
		if heap.ObjectIsExotic(o) {
			cx.resolve(o)
			if heap.ObjectIsExotic(o) {
				return o
			}
		}
		if heap.ObjectClass(o) == heap.ClassString && heap.ObjectStringLength(heap.ObjectExtState(o).(*heap.Object)) > 0 {
			return o
		}
		if heap.ObjectHasElement(o) {
			return o
		}
		if heap.ObjectShape(o).HasEnumerableString() {
			return o
		}
	}
	return nil
}

// forInVisitReceiver records the keys that the for-in iterator it visited on the receiver,
// which it is done with, for [forIn.hasVisited].
func (ag *agent) forInVisitReceiver(it *forIn) {
	it.receiverIndices = it.indices
	it.visited = make(map[heap.PropKey]struct{}, len(it.keys)+1)
	if it.length {
		it.visited[heap.NamedKey(ag.Key(heap.KeyLength))] = struct{}{}
	}
	for i, k := range it.keys {
		ag.PollAt(int64(i))
		if !k.IsSymbol() {
			it.visited[k] = struct{}{}
		}
	}
	// The missing indices below receiverIndices come first.
	n, _ := slices.BinarySearchFunc(it.missing, it.receiverIndices, func(k heap.PropKey, end uint32) int {
		if k.IsIndex() && k.Idx() < end {
			return -1
		}
		return 1
	})
	for i, k := range it.missing[n:] {
		ag.PollAt(int64(i))
		delete(it.visited, k)
	}
	it.missing = slices.Clip(it.missing[:n])
}

// hasVisited reports whether the for-in iterator it visited the key k. It must have moved on to a
// prototype.
func (it *forIn) hasVisited(k heap.PropKey) bool {
	if k.IsIndex() && k.Idx() < it.receiverIndices {
		_, missing := slices.BinarySearchFunc(it.missing, k.Idx(), func(k heap.PropKey, i uint32) int {
			return cmp.Compare(k.Idx(), i)
		})
		if !missing {
			return true
		}
	}
	_, ok := it.visited[k]
	return ok
}

// templateObject returns the template object of a tagged template, creating it on first use.
func (cx *ExecutionContext) templateObject(t *heap.TemplateSite) *heap.Object {
	if o := t.Object(); o != nil {
		return o
	}
	raw := heap.RealmNewTemplateArray(cx.realmPart, t.Raw())
	heap.ObjectMakePrivate(raw)
	o := heap.RealmNewTemplateArray(cx.realmPart, t.Cooked())
	heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyRaw), heap.RawObjectValue(raw), 0)
	heap.ObjectMakePrivate(o)
	t.SetObject(o)
	return o
}

// HostStringValue returns the Go string s, which is taken to be UTF-8, as a value.
// It panics when the encoded string exceeds [limits.MaxStringLength] bytes.
func (cx *ExecutionContext) HostStringValue(s string) heap.Value {
	return cx.NewStringUnpolled(HostStringText(s))
}

// HostPropKeyValue returns the property key for the Go string s, which is taken to be UTF-8.
// It panics when the encoded string exceeds [limits.MaxStringLength] bytes.
func (cx *ExecutionContext) HostPropKeyValue(s string) heap.PropKey {
	return heap.RealmKeyOfStringUnpolled(cx.realmPart, HostStringText(s))
}

// HostStringText converts UTF-8 to WTF-8 and panics if the maximum string length is exceeded.
func HostStringText(s string) wtf8.String {
	if len(s) > limits.MaxStringLength {
		panic(fmt.Sprintf("ekuma: string of %d bytes, more than %d", len(s), limits.MaxStringLength))
	}
	w := wtf8.FromValidUTF8(nil, s)
	if len(w) > limits.MaxStringLength {
		panic(fmt.Sprintf("ekuma: string of %d bytes, more than %d", len(w), limits.MaxStringLength))
	}
	return w
}

// StringFromGo returns the Go string s, which is taken to be UTF-8, as a value.
// It panics when the encoded string exceeds [limits.MaxStringLength] bytes.
func (cx *ExecutionContext) StringFromGo(s string) heap.Value {
	return cx.HostString(s, false)
}

// HostString returns the Go string s, which is taken to be UTF-8, as a value. When
// throwOnOverflow is true, a string whose encoded form exceeds [limits.MaxStringLength] bytes
// throws a RangeError; otherwise it panics.
func (cx *ExecutionContext) HostString(s string, throwOnOverflow bool) heap.Value {
	return cx.NewString(cx.hostWTF8(s, throwOnOverflow))
}

// HostPropKey returns the property key for the Go string s, which is taken to be UTF-8.
// When throwOnOverflow is true, a string whose encoded form exceeds [limits.MaxStringLength]
// bytes throws a RangeError; otherwise it panics.
func (cx *ExecutionContext) HostPropKey(s string, throwOnOverflow bool) heap.PropKey {
	return cx.KeyOfString(cx.hostWTF8(s, throwOnOverflow))
}

func (cx *ExecutionContext) hostWTF8(s string, throwOnOverflow bool) wtf8.String {
	if len(s) > limits.MaxStringLength {
		if throwOnOverflow {
			cx.ThrowRangeError("invalid string length")
		}
		panic(fmt.Sprintf("ekuma: string of %d bytes, more than %d", len(s), limits.MaxStringLength))
	}
	var poller poll.Poller
	if cx.entered.Load() > 0 || cx.canPoll() {
		poller = cx
	}
	w := wtf8.FromValidUTF8(poller, s)
	if len(w) > limits.MaxStringLength {
		if throwOnOverflow {
			cx.ThrowRangeError("invalid string length")
		}
		panic(fmt.Sprintf("ekuma: string of %d bytes, more than %d", len(w), limits.MaxStringLength))
	}
	return w
}

// iterReturn calls the return method of the iterator it without arguments, as
// AsyncIteratorClose does, and returns the result. It reports false when it is undefined
// or has no return method.
func (cx *ExecutionContext) iterReturn(it heap.Value) (heap.Value, bool) {
	if it.IsUndefined() {
		return heap.Undefined, false
	}
	m := cx.GetMethod(it, cx.Key(heap.KeyReturn))
	if m == nil {
		return heap.Undefined, false
	}
	return cx.Call(m, it), true
}

func (cx *ExecutionContext) throwNotIterResult(r heap.Value) {
	cx.ThrowTypeError("iterator result " + cx.DisplayString(r) + " is not an object")
}

// iterResultValue returns the value of the iterator result r, or reports true when it is done.
func (cx *ExecutionContext) iterResultValue(r heap.Value) (heap.Value, bool) {
	if !r.IsObject() {
		cx.throwNotIterResult(r)
	}
	if heap.ToBoolean(cx.GetV(r, cx.Key(heap.KeyDone))) {
		return heap.Undefined, true
	}
	return cx.GetV(r, cx.Key(heap.KeyValue)), false
}

// IteratorToList implements IteratorToList(GetIteratorFromMethod(v, method)).
func (cx *ExecutionContext) IteratorToList(v heap.Value, method *heap.Object) []heap.Value {
	if method == cx.Intrinsic(heap.IntrinsicArrayPrototypeValues) && !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindArray && heap.RealmArrayIterationPlain(cx.realmPart, heap.ValueRawObject(v)) {
		if elems, ok := heap.PollerCopyDenseElements(&cx.space.Poller, heap.ValueRawObject(v)); ok {
			return elems
		}
		// The length of a sparse array says nothing about the memory it holds.
		vals := MakeValuesInitialCap(int64(heap.ObjectElemCount(heap.ValueRawObject(v))))
		cx.iteratePlainArray(heap.ValueRawObject(v), func(e heap.Value) bool {
			vals = cx.AppendListValue(vals, e)
			return true
		})
		return vals
	}
	it := cx.Call(method, v)
	if !it.IsObject() {
		cx.ThrowTypeError("result of the Symbol.iterator method is not an object")
	}
	var vals []heap.Value
	cx.IterateRecord(it, cx.GetV(it, cx.Key(heap.KeyNext)), func(e heap.Value) bool {
		vals = cx.AppendListValue(vals, e)
		return true
	})
	return vals
}

// AppendListValue appends v to the list vals, throwing a RangeError when the list would be longer
// than [heap.MaxValueSliceLen].
func (cx *ExecutionContext) AppendListValue(vals []heap.Value, v heap.Value) []heap.Value {
	vals, ok := heap.AppendValue(cx, vals, v)
	if !ok {
		cx.ThrowRangeError("invalid array length")
	}
	return vals
}
