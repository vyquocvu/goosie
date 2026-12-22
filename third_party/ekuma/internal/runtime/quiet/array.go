// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// isArrayPlain is IsArray of v when v is not a proxy. It reports false as ok for a proxy.
func (q Context) isArrayPlain(v heap.Value) (is, ok bool) {
	o := heap.ValueRawObject(v)
	if o != nil && heap.ObjectClass(o) == heap.ClassProxy {
		return false, false
	}
	return o != nil && heap.ObjectKind(o) == heap.KindArray, true
}

// ArrayCtorPlain reports whether creating the result of a method for the array o
// makes a plain array, because o is an array with the original constructor of the current realm.
func (q Context) ArrayCtorPlain(o *heap.Object) bool {
	return heap.ObjectKind(o) == heap.KindArray && heap.RealmArrayCtorPlain(q.realm, o)
}

// ArraySpeciesPlain reports whether ArraySpeciesCreate(o, n) makes a plain ordinary Array
// without running JavaScript, either because o is not an Array and not a Proxy, or because o is
// an Array with the original constructor of the current realm.
func (q Context) ArraySpeciesPlain(o *heap.Object) bool {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return false
	}
	if heap.ObjectKind(o) != heap.KindArray {
		return true
	}
	return heap.RealmArrayCtorPlain(q.realm, o)
}

// ArraySpeciesCreatePlain returns a new array of the length n with the prototype
// %Array.prototype% when that is what ArraySpeciesCreate for o creates, because o is an array
// with the original constructor of the current realm. It reports false otherwise, and when n
// exceeds the largest array length.
func (q Context) ArraySpeciesCreatePlain(o *heap.Object, n int64) (*heap.Object, bool) {
	r := q.realm
	if !q.ArrayCtorPlain(o) || n > heap.MaxArrayIndex+1 {
		return nil, false
	}
	return r.ArrayCreate(uint32(n), heap.RealmIntrinsic(r, heap.IntrinsicArrayPrototype)), true
}

// NewArrayBuilder returns a builder for an array of approximately n elements.
func (q Context) NewArrayBuilder(n int) heap.ArrayBuilder {
	return heap.RealmNewArrayBuilder(q.realm, n)
}

// NewArrayCopy returns a new array with a copy of elems as its elements.
func (q Context) NewArrayCopy(elems []heap.Value) *heap.Object {
	return q.realm.NewArrayCopy(elems)
}

// NewArrayCopyOfLength returns a new array of the length n whose first elements are a copy of
// elems. n must not be less than len(elems).
func (q Context) NewArrayCopyOfLength(elems []heap.Value, n uint32) *heap.Object {
	return heap.RealmNewArrayCopyOfLength(q.realm, elems, n)
}

// AppendElement adds v at the end of the array o and returns the new length when it can do so directly.
func (q Context) AppendElement(o *heap.Object, v heap.Value) (uint32, bool) {
	return heap.RealmAppendElement(q.realm, o, v)
}

// AppendElementAt adds v at index n of the array o when o has length n and accepts it directly.
func (q Context) AppendElementAt(o *heap.Object, n int64, v heap.Value) bool {
	if heap.ObjectKind(o) != heap.KindArray || int64(heap.ObjectLength(o)) != n {
		return false
	}
	_, ok := heap.RealmAppendElement(q.realm, o, v)
	return ok
}

// AppendElements adds vals at the end of the array o and returns the new length.
func (q Context) AppendElements(o *heap.Object, vals []heap.Value) (uint32, bool) {
	return heap.RealmAppendElements(q.realm, o, vals)
}

// PrependElements adds vals at the start of the array o and returns the new length.
func (q Context) PrependElements(o *heap.Object, vals []heap.Value) (uint32, bool) {
	return heap.RealmPrependElements(q.realm, o, vals)
}

// ShiftSparseElements removes the first element of a plain sparse array stored in a private
// shape, shifts its remaining sparse indices down by one, and returns the removed value. It
// reports false and leaves o unchanged when the general shift path is needed.
func (q Context) ShiftSparseElements(o *heap.Object) (heap.Value, bool) {
	return heap.RealmShiftSparseElements(q.realm, o)
}

// FillElements stores v as the elements of the array o from start up to end, as
// Array.prototype.fill does when the length of o is n. It reports whether it filled the range
// and whether the range exceeds the dense storage limit.
func (q Context) FillElements(o *heap.Object, n, start, end int64, v heap.Value) (filled, overflow bool) {
	return heap.RealmFillElements(q.realm, o, n, start, end, v)
}

// AppendStringElements appends the code points of string v to the plain dense array o. It
// reports false without changing o when the elements of o might not fit in boxed storage then.
func (q Context) AppendStringElements(o *heap.Object, v heap.Value) bool {
	return heap.RealmAppendStringElements(q.realm, o, v)
}

// CopyElementList copies the dense elements of o into dst when o has no holes.
func (q Context) CopyElementList(dst []heap.Value, o *heap.Object) ([]heap.Value, bool) {
	return heap.RealmCopyElementList(q.realm, dst, o)
}

// SetDenseElements replaces all elements of the plain dense array o with vals followed by
// undefs undefined values when o is still a plain dense array whose length equals
// len(vals)+undefs. It reports false and leaves o unchanged otherwise.
func (q Context) SetDenseElements(o *heap.Object, vals []heap.Value, undefs int64) bool {
	return heap.RealmSetDenseElements(q.realm, o, vals, undefs)
}

// CopyElementsWithin copies count elements of the array o from from to to, as
// Array.prototype.copyWithin does when the length of o is n. It reports false when it did nothing.
func (q Context) CopyElementsWithin(o *heap.Object, n, to, from, count int64) bool {
	return heap.RealmCopyElementsWithin(q.realm, o, n, to, from, count)
}

// searchArray returns the index of the first element of the Array v that equals target, or -1,
// comparing with SameValueZero when sameValueZero is set and with IsStrictlyEqual otherwise. It
// reports false when v is not an Array or reading one of its elements could run JavaScript.
func (q Context) searchArray(v, target heap.Value, sameValueZero bool) (int64, bool) {
	o := heap.ValueRawObject(v)
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return -1, false
	}
	n := int64(heap.ObjectLength(o))
	found, next := q.SearchElements(o, 0, n, target, sameValueZero)
	if found < 0 && next < n {
		return -1, false
	}
	return found, true
}

// searchArrayBackward returns the index of the last element of the Array v that equals target
// with IsStrictlyEqual, or -1. It reports false when v is not an Array or reading one of its
// elements could run JavaScript.
func (q Context) searchArrayBackward(v, target heap.Value) (int64, bool) {
	o := heap.ValueRawObject(v)
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return -1, false
	}
	n := int64(heap.ObjectLength(o))
	if n == 0 {
		return -1, true
	}
	found, next := q.SearchElements(o, n-1, -1, target, false)
	if found < 0 && next >= 0 {
		return -1, false
	}
	return found, true
}

// SearchElements returns the first index of the elements of o from i toward end, which is
// excluded and may be below i, whose element equals target, comparing with SameValueZero when
// sameValueZero is set and with IsStrictlyEqual otherwise. It looks only at a run of elements
// that reading runs no JavaScript for, and returns -1 and the index after the run when the run
// has no such element.
func (q Context) SearchElements(o *heap.Object, i, end int64, target heap.Value, sameValueZero bool) (found, next int64) {
	return heap.RealmSearchElements(q.realm, o, i, end, target, sameValueZero)
}

// JoinStrings joins an array of the given length with sep when sep is ASCII, the elements are
// ASCII strings or packed numbers, and the result fits in [limits.MaxStringLength] bytes. It
// returns [heap.FastOverflow] when the result exceeds [limits.MaxStringLength] bytes.
func (q Context) JoinStrings(o *heap.Object, length int64, sep wtf8.String) (heap.Value, heap.FastResult) {
	return heap.RealmJoinStrings(q.realm, o, length, sep)
}

// JoinWouldOverflowFrom reports whether joining the remaining elements of the dense array o from
// start with sep, after written bytes have already been emitted, is guaranteed to exceed
// [limits.MaxStringLength] without observable side effects.
func (q Context) JoinWouldOverflowFrom(o *heap.Object, length, start, written int64, sep wtf8.String) bool {
	return heap.RealmJoinWouldOverflowFrom(q.realm, o, length, start, written, sep)
}

// AppendPackedJSONNumbers appends the comma-separated JSON number representations of o to dst when
// o is a packed numeric array of length n. It returns [heap.FastOverflow] when the result exceeds
// [limits.MaxStringLength] bytes.
func (q Context) AppendPackedJSONNumbers(dst []byte, o *heap.Object, n int64) ([]byte, heap.FastResult) {
	return heap.RealmAppendPackedJSONNumbers(q.realm, dst, o, n)
}

// ReverseElements reverses the order of the elements of the array o.
func (q Context) ReverseElements(o *heap.Object) bool {
	return heap.RealmReverseElements(q.realm, o)
}

// CopyArrayFromPlain returns a new array with a copy of the elements of o when o is a dense plain
// array whose iteration uses the original %Array.prototype.values% and %ArrayIteratorPrototype%.next.
func (q Context) CopyArrayFromPlain(o *heap.Object) (*heap.Object, bool) {
	if heap.ObjectKind(o) != heap.KindArray || !heap.RealmArrayIterationPlain(q.realm, o) {
		return nil, false
	}
	return heap.RealmNewArraySlice(q.realm, o, 0)
}

// CopyElementRange returns a new array with the elements of the array o from start up to end,
// as Array.prototype.slice creates it. A range that ends before it starts is empty.
func (q Context) CopyElementRange(o *heap.Object, start, end int64) (*heap.Object, bool) {
	return heap.RealmCopyElementRange(q.realm, o, start, end)
}

// CopyElementsReversed returns a new array with the elements of the array o in reverse order, as
// Array.prototype.toReversed creates it. It reports false when it did nothing.
func (q Context) CopyElementsReversed(o *heap.Object) (*heap.Object, bool) {
	return heap.RealmCopyElementsReversed(q.realm, o)
}

// CopyElementsSpliced returns a new array with the elements of the array o, whose length is n,
// where items replace skip elements from start, as Array.prototype.toSpliced creates it. start and
// skip must be within the length. It reports false when it did nothing.
func (q Context) CopyElementsSpliced(o *heap.Object, n, start, skip int64, items []heap.Value) (*heap.Object, bool) {
	return heap.RealmCopyElementsSpliced(q.realm, o, n, start, skip, items)
}

// SpliceElements replaces del elements of the array o from start on with items, and returns
// the removed elements as a new array, as Array.prototype.splice creates it.
// length is the length of o that start and del were checked against.
func (q Context) SpliceElements(o *heap.Object, length, start, del int64, items []heap.Value) (*heap.Object, bool) {
	return heap.RealmSpliceElements(q.realm, o, length, start, del, items)
}

// AppendElementsOf adds the elements of src at the end of the array dst. It does so when dst has
// the length n and as many elements, any of which can be holes, has the prototype
// %Array.prototype% and no other property, and accepts changes to its elements and its length,
// when src is an array with an own data property at every index below its length, and when the
// new length is at most [heap.MaxArrayIndex]+1. It reports false and leaves dst as it is
// otherwise.
func (q Context) AppendElementsOf(dst *heap.Object, n int64, src *heap.Object) bool {
	return heap.RealmAppendElementsOf(q.realm, dst, n, src)
}

// SkipHoles returns an index j with i <= j <= end such that neither o nor its prototypes have a
// property with an integer index from i to j-1. It returns i when that is not known without running
// JavaScript, and an index below the greatest one when that is far from i.
func (q Context) SkipHoles(o *heap.Object, i, end int64) int64 {
	return heap.RealmSkipHoles(q.realm, o, i, end)
}

// SkipHolesBackward returns an index j with end <= j <= i such that neither o nor its prototypes
// have a property with an integer index from j+1 to i. It returns i when that is not known without
// running JavaScript, and an index above the least one when that is far from i.
func (q Context) SkipHolesBackward(o *heap.Object, i, end int64) int64 {
	return heap.RealmSkipHolesBackward(q.realm, o, i, end)
}

// PlainDenseArray returns the object and element count of v when v is a plain dense array whose
// iteration uses the original %Array.prototype.values% and %ArrayIteratorPrototype%.next.
func (q Context) PlainDenseArray(v heap.Value) (*heap.Object, int, bool) {
	o := heap.ValueRawObject(v)
	if o == nil || heap.ObjectKind(o) != heap.KindArray || !heap.RealmArrayIterationPlain(q.realm, o) || !heap.ObjectElementsPlain(o) {
		return nil, 0, false
	}
	return o, heap.ObjectElemCount(o), true
}

// StoreTypedArrayNumbers stores the leading elements of src from 0 up to n that are numbers
// reading which runs no JavaScript into the non-BigInt typed array t from the element offset on,
// as far as they reach, and returns how many it stored.
func (q Context) StoreTypedArrayNumbers(t *heap.TypedArray, offset int, src *heap.Object, n int) int {
	return heap.RealmStoreTypedArrayNumbers(q.realm, t, offset, src, n)
}
