// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// ArrayIterator is the state of an Array Iterator object.
type ArrayIterator struct {
	// object is nil once the iterator is done.
	object    *heap.Object
	nextIndex int64
	kind      IterationKind
}

// NewArrayIterator returns an array iterator over object starting at nextIndex.
func NewArrayIterator(object *heap.Object, nextIndex int64, kind IterationKind) *ArrayIterator {
	return &ArrayIterator{
		object:    object,
		nextIndex: nextIndex,
		kind:      kind,
	}
}

func (it *ArrayIterator) Object() *heap.Object { return it.object }
func (it *ArrayIterator) NextIndex() int64     { return it.nextIndex }
func (it *ArrayIterator) SetNextIndex(i int64) { it.nextIndex = i }
func (it *ArrayIterator) Kind() IterationKind  { return it.kind }

// Release clears the target object reference once the iterator is exhausted.
func (it *ArrayIterator) Release() {
	it.object = nil
}

// Result returns what the iterator yields for key and value.
func (it *ArrayIterator) Result(q Context, key, value heap.Value) heap.Value {
	switch it.kind {
	case IterateKeys:
		return key
	case IterateValues:
		return value
	default:
		return heap.RawObjectValue(q.newArrayPair(key, value))
	}
}

// StepPlain advances the iterator when that neither runs code nor throws. It declines without
// advancing otherwise.
func (it *ArrayIterator) StepPlain(q Context) (key, value heap.Value, st PairStep) {
	if it == nil {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	r := q.realm
	o := it.object
	if o == nil {
		return heap.Undefined, heap.Undefined, PairDone
	}
	i := it.nextIndex
	var length int64
	switch {
	case heap.ObjectKind(o) == heap.KindArray:
		length = int64(heap.ObjectLength(o))
	case heap.ObjectClass(o) == heap.ClassTypedArray:
		t, _ := heap.ObjectTypedArrayState(o)
		if it.kind != IterateKeys && i <= heap.MaxArrayIndex {
			if b, ok := heap.TypedArrayElementBytes(t, uint32(i)); ok {
				value, ok = heap.SpaceElementFromBytes(r.Space, t.ElementType(), b)
				if !ok {
					return heap.Undefined, heap.Undefined, PairDeclined
				}
				it.nextIndex = i + 1
				heap.PollerPollAtIndex(&r.Space.Poller, i)
				return heap.Number(float64(i)), value, PairYielded
			}
			if t.ArrayBuffer().IsShared() {
				return it.stepShared(q, t)
			}
		}
		n, ok := t.Length()
		if !ok {
			return heap.Undefined, heap.Undefined, PairDeclined
		}
		length = int64(n)
	default:
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if i >= length {
		it.Release()
		return heap.Undefined, heap.Undefined, PairDone
	}
	key = heap.Number(float64(i))
	if it.kind == IterateKeys {
		it.nextIndex = i + 1
		return key, heap.Undefined, PairYielded
	}
	if e, ok := heap.ObjectElementAt(o, uint32(i)); ok && i <= heap.MaxArrayIndex {
		value = e
		it.nextIndex = i + 1
		heap.PollerPollAtIndex(&r.Space.Poller, i)
		return key, value, PairYielded
	}
	return heap.Undefined, heap.Undefined, PairDeclined
}

// stepShared is [ArrayIterator.StepPlain] for the next element of t, whose buffer is shared.
func (it *ArrayIterator) stepShared(q Context, t *heap.TypedArray) (key, value heap.Value, st PairStep) {
	i := it.nextIndex
	n, ok := t.Length()
	if !ok {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if i >= int64(n) {
		it.Release()
		return heap.Undefined, heap.Undefined, PairDone
	}
	x, ok := heap.TypedArrayLoadElement(t, int(i))
	if !ok {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	value, ok = heap.SpaceElementFromBits(q.realm.Space, t.ElementType(), x)
	if !ok {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	it.nextIndex = i + 1
	heap.PollerPollAtIndex(&q.realm.Space.Poller, i)
	return heap.Number(float64(i)), value, PairYielded
}
