// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"slices"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// objectTail keeps a 6-word layout (three words for elements, one for fn and two for ext).
const (
	_ = -uint(unsafe.Sizeof(objectTail{}) ^ (6 * unsafe.Sizeof(uintptr(0))))
)

// Truncated returns the first n values of s, and clears the others.
func Truncated[T any](s []T, n int) []T {
	clear(s[n:])
	return s[:n]
}

// WithoutLast returns s without its last value, which it clears.
func WithoutLast[T any](s []T) []T {
	n := len(s) - 1
	var zero T
	s[n] = zero
	return s[:n]
}

// slotCapOverflow is the sentinel in [Object.length] meaning the object's slot length and
// capacity overflow uint16 and are stored in [objectMeta]. Because non-overflowed objects satisfy
// slotLen <= slotCap < slotCapOverflow, length == slotCapOverflow (slotCap=0, slotLen=0xffff) is
// unique and automatically makes Raw.SlotCount() < Raw.SlotRoom() false.
const slotCapOverflow = 0xffff

func shapeSlotCount(s *Shape) int {
	if s == nil {
		return 0
	}
	if s.private {
		return len(s.order)
	}
	return int(s.count)
}

// slotAt returns a pointer to slot i of o.
func (o *Object) slotAt(i int) *Value {
	if ValidateExec && (i < 0 || i >= ObjectSlotCount(o)) {
		panic("storage: slot index out of range")
	}
	return (*Value)(unsafe.Add(unsafe.Pointer(o.slots), uintptr(i)*unsafe.Sizeof(Value{})))
}

// slotCount returns the number of active named property slots of o.
func (o *Object) slotCount() int {
	if o.slots == nil {
		return 0
	}
	if o.kind == KindArray {
		if m := o.meta(); m != nil && m.slotCap != 0 {
			return m.slotLen
		}
		return shapeSlotCount(o.shape)
	}
	if o.length == slotCapOverflow {
		return o.meta().slotLen
	}
	return int(uint16(o.length))
}

// slotRoom returns the allocated slot capacity of o.
func (o *Object) slotRoom() int {
	if o.slots == nil {
		return 0
	}
	if o.kind == KindArray {
		if m := o.meta(); m != nil && m.slotCap != 0 {
			return m.slotCap
		}
		return shapeSlotCount(o.shape)
	}
	if o.length == slotCapOverflow {
		return o.meta().slotCap
	}
	return int(o.length >> 16)
}

// slotsSlice returns the current slots of o as a slice with accurate len and cap.
func (o *Object) slotsSlice() []Value {
	if o.slots == nil {
		return nil
	}
	if o.kind == KindArray {
		if m := o.meta(); m != nil && m.slotCap != 0 {
			return unsafe.Slice(o.slots, m.slotCap)[:m.slotLen]
		}
		n := shapeSlotCount(o.shape)
		return unsafe.Slice(o.slots, n)
	}
	if o.length == slotCapOverflow {
		m := o.meta()
		return unsafe.Slice(o.slots, m.slotCap)[:m.slotLen]
	}
	return unsafe.Slice(o.slots, int(o.length>>16))[:int(uint16(o.length))]
}

// setSlots stores s as the slots of o.
func (o *Object) setSlots(s []Value) {
	n, c := len(s), cap(s)
	if c == 0 {
		o.slots = nil
	} else {
		o.slots = unsafe.SliceData(s)
	}
	if o.kind == KindArray {
		if c == 0 {
			if m := o.meta(); m != nil && m.slotCap != 0 {
				m.slotLen, m.slotCap = 0, 0
				if m.isEmpty() {
					o.objectTail.ext = nil
				}
			}
			return
		}
		if o.meta() == nil && o.pinned&pinnedSlots != 0 && n == c && n == shapeSlotCount(o.shape) {
			return
		}
		m := o.ensureMeta()
		m.slotLen, m.slotCap = n, c
		return
	}
	if c < slotCapOverflow {
		if o.length == slotCapOverflow {
			if m := o.meta(); m != nil {
				m.slotLen, m.slotCap = 0, 0
			}
		}
		o.length = uint32(n) | uint32(c)<<16
		return
	}
	o.length = slotCapOverflow
	m := o.ensureMeta()
	m.slotLen, m.slotCap = n, c
}

// initInlineSlots sets inline slots on a newly created non-array object with n <= c < slotCapOverflow.
func (o *Object) initInlineSlots(ptr *Value, n, c int) {
	if ValidateExec && (o.kind == KindArray || n < 0 || n > c || c >= slotCapOverflow) {
		panic("storage: invalid initInlineSlots")
	}
	o.slots = ptr
	o.length = uint32(n) | uint32(c)<<16
}

// initArraySlotRoom attaches preallocated inline slot storage to a newly created match-result array
// whose properties will be filled by DefineMatchResultProperties before any shape change.
func (o *Object) initArraySlotRoom(storage []Value) {
	if ValidateExec && (o.kind != KindArray || o.slots != nil) {
		panic("storage: invalid initArraySlotRoom")
	}
	if cap(storage) != 0 {
		o.slots = unsafe.SliceData(storage)
		// Record the preallocated capacity in the first unused slot so
		// DefineMatchResultProperties can verify room without allocating objectMeta.
		*o.slots = Number(float64(cap(storage)))
	}
}

// ensureArraySlotMeta records slotLen and slotCap in objectMeta for an array with exact-fit inline
// slots before its shape changes.
func (o *Object) ensureArraySlotMeta() {
	if o.kind == KindArray && o.slots != nil {
		if m := o.meta(); m == nil || m.slotCap == 0 {
			n := shapeSlotCount(o.shape)
			if n != 0 {
				m = o.ensureMeta()
				m.slotLen, m.slotCap = n, n
			}
		}
	}
}

// initSlots makes storage the slots of an object that has none.
func (o *Object) initSlots(storage []Value) {
	if ValidateExec && ObjectSlotCount(o) != 0 {
		panic("storage: InitSlots on an object with slots")
	}
	o.setSlots(storage)
}

// initCombinedElemsAndSlots attaches the first ne values of buf as the elements of o and the next
// ns values as its slots, marking both halves pinned so leaving either half clears it while the
// other half keeps buf reachable.
func (o *Object) initCombinedElemsAndSlots(buf []Value, ne, ns int) {
	if ValidateExec && (ne < 0 || ns < 0 || ne+ns > len(buf)) {
		panic("storage: invalid initCombinedElemsAndSlots")
	}
	if o.slots != nil {
		o.leaveSlots(o.slotsSlice())
	}
	o.pinned |= pinnedSlots | pinnedElems
	o.initElems(buf[:ne:ne])
	o.setSlots(buf[ne : ne+ns : ne+ns])
}

// fillSlots copies vals to the slots of an object that has none.
func (o *Object) fillSlots(vals []Value) {
	if ValidateExec && ObjectSlotCount(o) != 0 {
		panic("storage: fillSlots on an object with slots")
	}
	old := o.slotsSlice()
	o.setSlots(appendSlice(&o.shape.space.Poller, old[:0], vals))
}

// appendSlot appends v to the slots of o.
func (o *Object) appendSlot(v Value) {
	old := o.slotsSlice()
	next := append(old, v)
	o.setSlots(next)
	if cap(next) != cap(old) {
		o.leaveSlots(old)
	}
}

// ObjectReserveSlots gives the slots of o room for n more values.
func ObjectReserveSlots(o *Object, n int) {
	if old := o.slotsSlice(); cap(old)-len(old) < n {
		o.setSlots(growValues(&o.shape.space.Poller, old, n))
		o.leaveSlots(old)
	}
}

// slicesOverlap reports whether the backing storage of a and b up to their capacities overlap.
func slicesOverlap(a, b []Value) bool {
	if cap(a) == 0 || cap(b) == 0 {
		return false
	}
	aStart := uintptr(unsafe.Pointer(unsafe.SliceData(a)))
	aEnd := aStart + uintptr(cap(a))*unsafe.Sizeof(Value{})
	bStart := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	bEnd := bStart + uintptr(cap(b))*unsafe.Sizeof(Value{})
	return aStart < bEnd && bStart < aEnd
}

// leaveSlots clears old, storage that the slots of o have moved out of, when it stays reachable.
func (o *Object) leaveSlots(old []Value) {
	// Inline caches point into the slots of global objects and of prototypes.
	if o.pinned&(pinnedSlots|pinnedGlobalSlots) != 0 || o.flags&objIsProto != 0 {
		clear(old)
	} else if ValidateExec && len(old) > 0 && !o.isPacked() && o.elemsCap > 0 && slicesOverlap(old, o.valueElems()) {
		panic("storage: leaveSlots skipped clearing slots overlapping elems")
	}
	o.pinned &^= pinnedSlots
}

// leaveElems clears old, storage that the elements of o have moved out of, when it is pinned and
// so stays reachable. Shared storage stays as it is, and the new elements of o are its own.
func (o *Object) leaveElems(old []Value) {
	if o.pinned&pinnedElems != 0 {
		clear(old)
	} else if ValidateExec && o.pinned&sharedElems == 0 && len(old) > 0 && o.slotRoom() > 0 && slicesOverlap(old, o.slotsSlice()) {
		panic("storage: leaveElems skipped clearing elems overlapping slots")
	}
	// The elements of o are no longer shared, if they were.
	o.pinned &^= pinnedElems | sharedElems
}

// ownElems gives o elements of its own in place of shared ones, so that they can be changed in
// place.
func (o *Object) ownElems() {
	o.ensureUnpacked()
	if o.pinned&sharedElems != 0 {
		o.copySharedElems()
	}
}

// copySharedElems is ownElems for an object with shared elements. It stays out of line so that
// ownElems can be inlined.
//
//go:noinline
func (o *Object) copySharedElems() {
	src := o.valueElems()
	dst := poll.MakeSlice[Value](&o.shape.space.Poller, len(src))
	Copy(&o.shape.space.Poller, dst, src)
	o.ownTail().setValueElems(dst)
	o.pinned &^= sharedElems
}

// ownNums gives o packed float64 elements of its own in place of shared ones, so that they can be
// changed in place.
func (o *Object) ownNums() {
	if o.pinned&sharedElems != 0 {
		o.copySharedNums()
	}
}

// copySharedNums is ownNums for an object with shared packed float64 elements. It stays out of line
// so that ownNums can be inlined.
//
//go:noinline
func (o *Object) copySharedNums() {
	src := o.float64Elems()
	dst := poll.MakeSlice[float64](&o.shape.space.Poller, len(src))
	Copy(&o.shape.space.Poller, dst, src)
	o.setSharedNums(dst)
}

func (o *Object) setSharedNums(nums []float64) {
	o.ownTail().setFloat64Elems(nums)
	o.pinned &^= sharedElems
}

// replaceSlots makes slots, which holds the values that remain, the slots of o.
func (o *Object) replaceSlots(slots []Value) {
	o.leaveSlots(o.slotsSlice())
	o.setSlots(slots)
}

// detachSlots moves the first n slots of o to new storage with room for room values, and returns
// the old storage with all the slots. The caller must call leaveSlots with it after reading the
// others.
func (o *Object) detachSlots(n, room int) []Value {
	old := o.slotsSlice()
	p := &o.shape.space.Poller
	slots := poll.MakeSliceCap[Value](p, n, room)
	Copy(p, slots, old[:n])
	o.setSlots(slots)
	return old
}

// detachElems detaches and returns the dense elements slice of o, leaving o with no dense elements.
func (o *Object) detachElems() []Value {
	old := o.valueElems()
	o.clearElems()
	return old
}

// truncateSlots removes the slots beyond the first n.
func (o *Object) truncateSlots(n int) {
	o.setSlots(Truncated(o.slotsSlice(), n))
}

// removeSlot removes the slot i, moving the later ones down.
func (o *Object) removeSlot(i int) {
	s := o.slotsSlice()
	n := len(s) - 1
	copy(s[i:], s[i+1:])
	s[n] = Value{}
	o.setSlots(s[:n])
}

const (
	packElemsThreshold = MaxInlineObjectValues

	// packObjectElemsThreshold is the initial boxed element capacity of plain objects, at which
	// dense numeric elements pack into packedNums on their first growth.
	packObjectElemsThreshold = 12

	// packedIntThreshold is the length from which an all-int32 packed numeric array that an
	// operation builds is stored as []int32. appendNum compacts the all-int32 []float64
	// elements of an array that is full at or above this length.
	packedIntThreshold = 128

	// Limit the number of buffer allocations when growing to MaxPresizedElems.
	packedGrowthThreshold = 256
)

func isInt32Val(x float64) (int32, bool) {
	iv := int32(x)
	return iv, float64(iv) == x && (iv != 0 || math.Float64bits(x) == 0)
}

func newPackedNums(p *Poller, n int) []float64 {
	if n <= 2*packElemsThreshold {
		return poll.MakeSliceCap[float64](p, n, 2*packElemsThreshold)
	}
	return poll.MakeSlice[float64](p, n)
}

func (o *Object) isPacked() bool {
	return o.pinned&packedMask != 0
}

func (o *Object) isPackedNums() bool {
	return o.pinned&packedNums != 0
}

func (o *Object) isPackedInts() bool {
	return o.pinned&packedInts != 0
}

func (t *objectTail) setValueElems(elems []Value) {
	t.elemsData = unsafe.Pointer(unsafe.SliceData(elems))
	t.elemsLen = len(elems)
	t.elemsCap = cap(elems)
}

func (t *objectTail) setFloat64Elems(nums []float64) {
	t.elemsData = unsafe.Pointer(unsafe.SliceData(nums))
	t.elemsLen = len(nums)
	t.elemsCap = cap(nums)
}

func (t *objectTail) setInt32Elems(ints []int32) {
	t.elemsData = unsafe.Pointer(unsafe.SliceData(ints))
	t.elemsLen = len(ints)
	t.elemsCap = cap(ints)
}

func (t *objectTail) clearElems() {
	t.elemsData = nil
	t.elemsLen = 0
	t.elemsCap = 0
}

// valueElems returns the boxed Value elements of o.
func (o *Object) valueElems() []Value {
	if ValidateExec && o.isPacked() {
		panic("storage: valueElems on a packed array")
	}
	return unsafe.Slice((*Value)(o.elemsData), o.elemsCap)[:o.elemsLen]
}

// float64Elems returns the packed float64 elements of o.
func (o *Object) float64Elems() []float64 {
	if ValidateExec && !o.isPackedNums() {
		panic("storage: float64Elems on a non-packed-float64 array")
	}
	return unsafe.Slice((*float64)(o.elemsData), o.elemsCap)[:o.elemsLen]
}

// int32Elems returns the packed int32 elements of o.
func (o *Object) int32Elems() []int32 {
	if ValidateExec && !o.isPackedInts() {
		panic("storage: int32Elems on a non-packed-int32 array")
	}
	return unsafe.Slice((*int32)(o.elemsData), o.elemsCap)[:o.elemsLen]
}

// setFloat64Elems makes nums the packed float64 elements of o.
func (o *Object) setFloat64Elems(nums []float64) {
	if ValidateExec && !o.isPackedNums() {
		panic("storage: setFloat64Elems on a non-packed-float64 array")
	}
	o.ownTail().setFloat64Elems(nums)
}

// setInt32Elems makes ints the packed int32 elements of o.
func (o *Object) setInt32Elems(ints []int32) {
	if ValidateExec && !o.isPackedInts() {
		panic("storage: setInt32Elems on a non-packed-int32 array")
	}
	o.ownTail().setInt32Elems(ints)
}

func setPackedElems[T int32 | float64](o *Object, elems []T) {
	if ValidateExec && !o.isPacked() {
		panic("storage: setPackedElems on a non-packed array")
	}
	t := o.ownTail()
	t.elemsData = unsafe.Pointer(unsafe.SliceData(elems))
	t.elemsLen = len(elems)
	t.elemsCap = cap(elems)
}

// checkedArrayLength reports whether base+add is a valid dense array length and returns that length.
func checkedArrayLength(base int64, add int) (uint32, bool) {
	total := base + int64(add)
	if total < 0 || total > int64(denseSliceLimit()) {
		return 0, false
	}
	return uint32(total), true
}

func (o *Object) packNums(nums []float64) {
	if ValidateExec && o.isPacked() {
		panic("storage: packNums on a packed array")
	}
	o.replaceElems(nil)
	o.clearShiftedElems()
	o.pinned |= packedNums
	o.setFloat64Elems(nums)
}

func (o *Object) packInts(ints []int32) {
	if ValidateExec && o.isPacked() {
		panic("storage: packInts on a packed array")
	}
	o.replaceElems(nil)
	o.clearShiftedElems()
	o.pinned |= packedInts
	o.setInt32Elems(ints)
}

// setBoxedElems transitions o from any packed numeric representation back to boxed Value
// elements, clearing packed flags and stale shifted-element metadata together.
func (o *Object) setBoxedElems(elems []Value) {
	if ValidateExec && o.pinned&packedMask == packedMask {
		panic("storage: both PackedNums and PackedInts set")
	}
	o.pinned &^= packedMask | sharedElems
	o.setElems(elems)
	o.clearShiftedElems()
}

//go:noinline
func (o *Object) widenIntsToNums() {
	if ValidateExec && (!o.isPackedInts() || o.isPackedNums()) {
		panic("storage: widenIntsToNums on non-PackedInts array")
	}
	ints := o.int32Elems()
	nums := poll.MakeSliceCap[float64](&o.shape.space.Poller, len(ints), min(cap(ints), denseSliceLimit()))
	for i, v := range ints {
		PollerPollAtIndex(&o.shape.space.Poller, int64(i))
		nums[i] = float64(v)
	}
	o.clearShiftedElems()
	o.pinned = o.pinned&^packedInts | packedNums
	o.setFloat64Elems(nums)
}

// setElems makes elems the elements of o, which may not have a tail of its own yet.
func (o *Object) setElems(elems []Value) {
	if ValidateExec && o.isPacked() {
		panic("storage: setElems on a packed array")
	}
	o.ownTail().setValueElems(elems)
}

// initElems makes storage the elements of an object that has none.
func (o *Object) initElems(storage []Value) {
	if ValidateExec && (o.isPacked() || o.elemsLen != 0) {
		panic("storage: InitElems on an object with elements")
	}
	o.setElems(storage)
}

// valueRoom returns a capacity for a slice that holds need values: want or need, whichever is
// more, but no more than MaxValueSliceLen unless need is.
func valueRoom(need, want int) int {
	if int64(want) > maxDenseValueSliceLen.Load() {
		want = int(maxDenseValueSliceLen.Load())
	}
	return max(need, want)
}

// growValues is slices.Grow for values. The capacity of the result exceeds MaxValueSliceLen only
// when len(s)+n does.
func growValues(p *Poller, s []Value, n int) []Value {
	need := len(s) + n
	if need <= poll.Interval && int64(need) <= maxDenseValueSliceLen.Load()/4 {
		// The growth of append stays well below the limit.
		return slices.Grow(s, n)
	}
	if need <= cap(s) {
		return s
	}
	grown := poll.MakeSliceCap[Value](p, len(s), valueRoom(need, cap(s)+cap(s)/4))
	Copy(p, grown, s)
	return grown
}

// appendValues is appendSlice for values, growing dst as growValues does.
func appendValues(p *Poller, dst, src []Value) []Value {
	n := len(dst)
	dst = growValues(p, dst, len(src))
	dst = dst[:n+len(src)]
	Copy(p, dst[n:], src)
	return dst
}

// elemsFit reports whether the current representation can hold n elements after the operation.
func (o *Object) elemsFit(n int64, numeric bool) bool {
	return n <= maxDenseValueSliceLen.Load() || numeric && o.isPacked() && n <= int64(denseSliceLimit())
}

// ObjectElemsOverflow reports whether n elements would exceed the storage limit.
// If numeric is true, all new elements must be numbers.
func ObjectElemsOverflow(o *Object, n int64, numeric bool) bool {
	return !o.elemsFit(n, numeric)
}

// ObjectElemOverflows reports whether storing v as the element i of o, as an own property with the
// attributes flags, would exceed the storage limit.
func ObjectElemOverflows(o *Object, i uint32, v Value, flags uint8) bool {
	// Boxed elements past the limit become sparse.
	return o.isPacked() && o.packedElemOverflows(i, v, flags)
}

func (o *Object) packedElemOverflows(i uint32, v Value, flags uint8) bool {
	n := int64(o.elemsLen)
	if flags == FlagsData && v.o == numberObject && int64(i) <= n {
		return int64(i) >= int64(denseSliceLimit())
	}
	if int64(i) == n {
		n++
	}
	return n > maxDenseValueSliceLen.Load()
}

// reserveElems gives the elements of o room for n more elements. The elements must fit in boxed
// storage of len(elements)+n values.
func (o *Object) reserveElems(n int) {
	if o.isPacked() {
		o.unpackNums(n)
	}
	if o.elemsCap-o.elemsLen < n {
		o.moveElems(n)
	}
}

// moveElems moves the elements of o to new storage with room for n more elements.
// It stays out of line so that ReserveElems can be inlined.
//
//go:noinline
func (o *Object) moveElems(n int) {
	elems := o.valueElems()
	if cap(elems) == 0 {
		o.setElems(poll.MakeSliceCap[Value](&o.shape.space.Poller, 0, valueRoom(n, MinElems)))
		return
	}
	o.ownTail().setValueElems(growValues(&o.shape.space.Poller, elems, n))
	o.leaveElems(elems)
}

// ObjectAppendElem appends v to the elements of o. It reports false without changing o when
// [ObjectElemsOverflow] reports true for them with one more element.
func ObjectAppendElem(o *Object, v Value) bool {
	if o.isPacked() {
		if v.o == numberObject {
			if o.elemsLen >= denseSliceLimit() {
				return false
			}
			o.touchProtoElems()
			o.appendNum(v.n)
			return true
		}
		if !o.elemsFit(int64(o.elemsLen)+1, false) {
			return false
		}
		o.unpackNums(1)
	}
	elems := o.valueElems()
	if len(elems) == cap(elems) && !o.elemsFit(int64(len(elems))+1, false) {
		return false
	}
	o.touchProtoElems()
	// Keep small arrays and plain objects in their initial storage until they need a new allocation.
	if len(elems) == cap(elems) && v.o == numberObject &&
		(len(elems) >= packElemsThreshold || o.kind == KindObject && len(elems) == packObjectElemsThreshold) &&
		o.tryPackNums(v.n) {
		return true
	}
	if cap(elems) == 0 {
		// An object without elements may not have a tail of its own.
		initCap := MinElems
		if o.kind == KindObject {
			initCap = packObjectElemsThreshold
		}
		o.setElems(poll.MakeSliceCap[Value](&o.shape.space.Poller, 0, valueRoom(1, initCap)))
		elems = o.valueElems()
	}
	grown := elems
	if len(grown) == cap(grown) {
		grown = growValues(&o.shape.space.Poller, grown, 1)
	}
	o.ownTail().setValueElems(append(grown, v))
	if o.elemsCap != cap(elems) {
		o.leaveElems(elems)
	}
	return true
}

func (o *Object) appendNum(v float64) {
	if o.isPackedInts() {
		if iv, ok := isInt32Val(v); ok {
			ints := o.int32Elems()
			n := len(ints)
			if n == cap(ints) {
				switch {
				case n >= poll.Interval:
					o.setInt32Elems(appendSlice(&o.shape.space.Poller, ints, []int32{iv}))
					return
				case n >= packedGrowthThreshold && n < MaxPresizedElems:
					grown := poll.MakeSliceCap[int32](&o.shape.space.Poller, n, min(2*n, MaxPresizedElems))
					copy(grown, ints)
					ints = grown
				}
			}
			o.setInt32Elems(append(ints, iv))
			return
		}
		o.widenIntsToNums()
	}
	if o.pinned&sharedElems != 0 {
		old := o.float64Elems()
		n := len(old)
		grown := poll.MakeSliceCap[float64](&o.shape.space.Poller, n+1, min(denseSliceLimit(), max(2*n, 2*packElemsThreshold)))
		Copy(&o.shape.space.Poller, grown, old)
		grown[n] = v
		o.setSharedNums(grown)
		return
	}
	nums := o.float64Elems()
	n := len(nums)
	if n == cap(nums) {
		if o.kind == KindArray && n >= packedIntThreshold {
			if iv, ok := isInt32Val(v); ok {
				capHint := min(denseSliceLimit(), max(2*n, n+1))
				if ints, ok := intsOf(&o.shape.space.Poller, nums, capHint); ok {
					o.pinned = o.pinned&^packedNums | packedInts
					o.setInt32Elems(append(ints, iv))
					return
				}
			}
		}
		switch {
		case n >= poll.Interval:
			o.setFloat64Elems(appendSlice(&o.shape.space.Poller, nums, []float64{v}))
			return
		case n >= packedGrowthThreshold && n < MaxPresizedElems:
			grown := poll.MakeSliceCap[float64](&o.shape.space.Poller, n, min(2*n, MaxPresizedElems))
			copy(grown, nums)
			nums = grown
		}
	}
	o.setFloat64Elems(append(nums, v))
}

// tryPackNums replaces a full buffer with room for one more numeric element.
func (o *Object) tryPackNums(v float64) bool {
	elems := o.valueElems()
	n := len(elems)
	if o.flags != 0 || o.pinned&sharedElems != 0 || n >= denseSliceLimit() {
		return false
	}
	switch o.kind {
	case KindArray:
		if n < packElemsThreshold {
			return false
		}
	case KindObject:
		if o.class != ClassObject || (n != packObjectElemsThreshold && n != packElemsThreshold) {
			return false
		}
		if o.shape == nil || o.shape.realm == nil || !RealmNewObjectElementsPlain(o.shape.realm, o) {
			return false
		}
	default:
		return false
	}
	p := &o.shape.space.Poller
	kind := classifyItems(p, elems)
	if kind == itemsBoxed {
		return false
	}
	capHint := min(denseSliceLimit(), max(2*n, n+1))
	if o.kind == KindArray && o.length > uint32(capHint) && o.length <= MaxPresizedElems {
		capHint = int(o.length)
	}
	if o.kind == KindArray && kind == itemsInts && n >= packedIntThreshold {
		if iv, ok := isInt32Val(v); ok {
			ints := poll.MakeSliceCap[int32](p, n+1, capHint)
			writeInts(p, ints[:n], elems)
			ints[n] = iv
			o.packInts(ints)
			return true
		}
	}
	nums := poll.MakeSliceCap[float64](p, n+1, capHint)
	writeNums(p, nums[:n], elems)
	nums[n] = v
	o.packNums(nums)
	return true
}

func allNumeric(p *Poller, vals []Value) bool {
	for i, v := range vals {
		if v.o != numberObject {
			return false
		}
		if i%poll.Interval == poll.Interval-1 {
			p.Poll()
		}
	}
	return true
}

type itemsStorage uint8

const (
	itemsBoxed itemsStorage = iota
	itemsNums
	itemsInts
)

func classifyItems(p *Poller, vals []Value) itemsStorage {
	kind := itemsInts
	for i, v := range vals {
		if v.o != numberObject {
			return itemsBoxed
		}
		if kind == itemsInts {
			if _, ok := isInt32Val(v.n); !ok {
				kind = itemsNums
			}
		}
		if i%poll.Interval == poll.Interval-1 {
			p.Poll()
		}
	}
	return kind
}

func writeNums(p *Poller, dst []float64, vals []Value) {
	for i, v := range vals {
		if i > 0 && i%poll.Interval == 0 {
			p.Poll()
		}
		dst[i] = v.n
	}
}

func writeInts(p *Poller, dst []int32, vals []Value) {
	for i, v := range vals {
		if i > 0 && i%poll.Interval == 0 {
			p.Poll()
		}
		dst[i] = int32(v.n)
	}
}

func widenInts(p *Poller, dst []float64, src []int32) {
	for i, v := range src {
		if i > 0 && i&(poll.Interval-1) == 0 {
			p.Poll()
		}
		dst[i] = float64(v)
	}
}

func appendIntsToNums(p *Poller, dst []float64, src []int32) []float64 {
	oldLen := len(dst)
	newLen := oldLen + len(src)
	if newLen > cap(dst) {
		room := cap(dst)
		grown := poll.MakeSliceCap[float64](p, newLen, packedCapacity(room, newLen))
		Copy(p, grown, dst)
		dst = grown
	} else {
		dst = dst[:newLen]
	}
	widenInts(p, dst[oldLen:], src)
	return dst
}

// appendNumericValues appends numeric values to an array, packing its own numeric elements on growth.
func (o *Object) appendNumericValues(p *Poller, vals []Value) bool {
	if o.isPacked() {
		if o.isPackedInts() {
			switch classifyItems(p, vals) {
			case itemsBoxed:
				return false
			case itemsInts:
				ints := o.int32Elems()
				n, newLen := len(ints), len(ints)+len(vals)
				if newLen > cap(ints) {
					room := cap(ints)
					grown := poll.MakeSliceCap[int32](p, newLen, packedCapacity(room, newLen))
					Copy(p, grown, ints)
					ints = grown
				}
				ints = ints[:newLen]
				writeInts(p, ints[n:], vals)
				o.setInt32Elems(ints)
				return true
			}
			o.widenIntsToNums()
		} else if !allNumeric(p, vals) {
			return false
		}
		if o.pinned&sharedElems != 0 {
			old := o.float64Elems()
			n, newLen := len(old), len(old)+len(vals)
			grown := poll.MakeSliceCap[float64](p, newLen, min(denseSliceLimit(), max(newLen, 2*n, 2*packElemsThreshold)))
			Copy(p, grown, old)
			writeNums(p, grown[n:], vals)
			o.setSharedNums(grown)
			return true
		}
		nums := o.float64Elems()
		n, newLen := len(nums), len(nums)+len(vals)
		if newLen > cap(nums) {
			room := cap(nums)
			grown := poll.MakeSliceCap[float64](p, newLen, packedCapacity(room, newLen))
			Copy(p, grown, nums)
			nums = grown
		}
		nums = nums[:newLen]
		writeNums(p, nums[n:], vals)
		o.setFloat64Elems(nums)
		return true
	}
	elems := o.valueElems()
	n := len(elems) + len(vals)
	if n <= max(cap(elems), packElemsThreshold) || o.flags != 0 || o.pinned&sharedElems != 0 {
		return false
	}
	if n >= packedIntThreshold {
		vk := classifyItems(p, vals)
		if vk == itemsBoxed {
			return false
		}
		ek := classifyItems(p, elems)
		if ek == itemsBoxed {
			return false
		}
		if vk == itemsInts && ek == itemsInts {
			ints := poll.MakeSlice[int32](p, n)
			writeInts(p, ints, elems)
			writeInts(p, ints[len(elems):], vals)
			o.packInts(ints)
			return true
		}
	} else if !allNumeric(p, vals) || !allNumeric(p, elems) {
		return false
	}
	nums := newPackedNums(p, n)
	writeNums(p, nums, elems)
	writeNums(p, nums[len(elems):], vals)
	o.packNums(nums)
	return true
}

func (o *Object) ensureUnpacked() {
	if o.isPacked() {
		o.unpackNums(0)
	}
}

//go:noinline
func (o *Object) unpackNums(extra int) {
	if o.isPackedInts() {
		ints := o.int32Elems()
		n := len(ints)
		room := max(cap(ints), MinElems)
		if room-n < extra {
			room = max(n+extra, room+room/4)
		}
		elems := poll.MakeSliceCap[Value](&o.shape.space.Poller, n, valueRoom(n+extra, room))
		boxInts(&o.shape.space.Poller, elems, ints)
		o.setBoxedElems(elems)
		return
	}
	nums := o.float64Elems()
	n := len(nums)
	room := max(cap(nums), MinElems)
	if room-n < extra {
		room = max(n+extra, room+room/4)
	}
	elems := poll.MakeSliceCap[Value](&o.shape.space.Poller, n, valueRoom(n+extra, room))
	boxNums(&o.shape.space.Poller, elems, nums)
	// Overwrite the element buffer with the boxed elements so the old float64 storage is released.
	o.setBoxedElems(elems)
}

func boxNums(p *Poller, dst []Value, nums []float64) {
	for i, n := range nums {
		if i > 0 && i%poll.Interval == 0 {
			p.Poll()
		}
		dst[i] = Number(n)
	}
}

func boxInts(p *Poller, dst []Value, ints []int32) {
	for i, n := range ints {
		if i > 0 && i%poll.Interval == 0 {
			p.Poll()
		}
		dst[i] = Number(float64(n))
	}
}

// ObjectElemsStorage returns the number of values that the storage of the elements of o has room
// for, counting those before the elements that removing the first elements left unused.
func ObjectElemsStorage(o *Object) int {
	n := ObjectElemRoom(o)
	if m := o.meta(); m != nil && m.shiftedCap == n {
		n += m.shiftedElems
	}
	return n
}

// elemsOversized reports whether the elements of o use at most a quarter of their storage
// and the storage is larger than minShrinkElems.
func (o *Object) elemsOversized() bool {
	return ElemsStorageOversized(ObjectElemCount(o), ObjectElemsStorage(o))
}

// ElemsStorageOversized reports whether count elements leave too much storage unused.
func ElemsStorageOversized(count, room int) bool {
	return room > minShrinkElems && count <= room/4
}

// reallocElems moves the elements of o to new storage with room for as many elements again.
func (p *Poller) reallocElems(o *Object) {
	if o.isPackedInts() {
		old := o.int32Elems()
		n := len(old)
		ints := poll.MakeSliceCap[int32](p, n, min(denseSliceLimit(), max(2*n, MinElems)))
		Copy(p, ints, old)
		o.setInt32Elems(ints)
		o.clearShiftedElems()
		return
	}
	if o.isPackedNums() {
		old := o.float64Elems()
		n := len(old)
		nums := poll.MakeSliceCap[float64](p, n, min(denseSliceLimit(), max(2*n, MinElems)))
		Copy(p, nums, old)
		o.setSharedNums(nums)
		o.clearShiftedElems()
		return
	}
	old := o.valueElems()
	elems := poll.MakeSliceCap[Value](p, len(old), valueRoom(len(old), max(2*len(old), MinElems)))
	Copy(p, elems, old)
	o.replaceElems(elems)
}

// ObjectMoveElemsTo moves the elements of o to new storage with room for room elements in all.
func ObjectMoveElemsTo(o *Object, room int) {
	room = min(room, denseSliceLimit())
	if o.isPackedInts() {
		old := o.int32Elems()
		ints := poll.MakeSliceCap[int32](&o.shape.space.Poller, len(old), room)
		Copy(&o.shape.space.Poller, ints, old)
		o.setInt32Elems(ints)
		o.clearShiftedElems()
		return
	}
	if o.isPackedNums() {
		old := o.float64Elems()
		// The elements would compact to int32 values on growth past packedIntThreshold, which
		// the room prevents.
		if o.kind == KindArray && room >= packedIntThreshold {
			if ints, ok := intsOf(&o.shape.space.Poller, old, room); ok {
				o.pinned = o.pinned&^(packedNums|sharedElems) | packedInts
				o.setInt32Elems(ints)
				o.clearShiftedElems()
				return
			}
		}
		nums := poll.MakeSliceCap[float64](&o.shape.space.Poller, len(old), room)
		Copy(&o.shape.space.Poller, nums, old)
		o.setSharedNums(nums)
		o.clearShiftedElems()
		return
	}
	old := o.valueElems()
	elems := poll.MakeSliceCap[Value](&o.shape.space.Poller, len(old), valueRoom(len(old), room))
	Copy(&o.shape.space.Poller, elems, old)
	o.replaceElems(elems)
}

// ObjectPackElemsTo is like [ObjectMoveElemsTo] but also unboxes numeric array elements.
func ObjectPackElemsTo(o *Object, room int) {
	room = min(room, denseSliceLimit())
	// Numeric elements would pack when they outgrow boxed storage of packElemsThreshold
	// elements, which the room prevents.
	if o.isPacked() || room <= packElemsThreshold || !o.packElemsTo(room) {
		ObjectMoveElemsTo(o, room)
	}
}

// packElemsTo packs the boxed elements of o into new storage with room for room elements in
// all, and reports whether it did. It does so when o is an array whose elements are all numbers.
func (o *Object) packElemsTo(room int) bool {
	if o.kind != KindArray || o.flags != 0 || o.pinned&sharedElems != 0 {
		return false
	}
	p := &o.shape.space.Poller
	elems := o.valueElems()
	switch classifyItems(p, elems) {
	case itemsBoxed:
		return false
	case itemsInts:
		// As ArrayBuilder collects the elements of a long array.
		if room >= packedIntThreshold {
			ints := poll.MakeSliceCap[int32](p, len(elems), room)
			writeInts(p, ints, elems)
			o.packInts(ints)
			return true
		}
	}
	nums := poll.MakeSliceCap[float64](p, len(elems), room)
	writeNums(p, nums, elems)
	o.packNums(nums)
	return true
}

// intsOf returns nums as int32 values in storage with room for room values, and reports whether
// they are all int32 values.
func intsOf(p *Poller, nums []float64, room int) ([]int32, bool) {
	for i, x := range nums {
		PollerPollAtIndex(p, int64(i))
		if _, ok := isInt32Val(x); !ok {
			return nil, false
		}
	}
	ints := poll.MakeSliceCap[int32](p, len(nums), room)
	for i, x := range nums {
		PollerPollAtIndex(p, int64(i))
		ints[i] = int32(x)
	}
	return ints, true
}

// replaceElems makes elems, which holds the values that remain, the elements of o.
func (o *Object) replaceElems(elems []Value) {
	if ValidateExec && o.isPacked() {
		panic("storage: replaceElems on a packed array")
	}
	o.leaveElems(o.valueElems())
	o.setElems(elems)
	o.clearShiftedElems()
}

func (o *Object) clearShiftedElems() {
	if m := o.meta(); m != nil {
		m.shiftedElems, m.shiftedCap = 0, 0
	}
}

// clearLeft clears *v, a value that the storage of the elements keeps after a removal, unless *v
// is a number.
func clearLeft(v *Value) {
	// A number left in the storage keeps nothing alive.
	if v.o != numberObject {
		*v = Value{}
	}
}

// shiftElem removes the first element without moving the others. The storage keeps its size: see
// elemsOversized.
func (o *Object) shiftElem() {
	elems := o.valueElems()
	o.recordShift(cap(elems))
	elems[0] = Value{}
	o.setElems(elems[1:])
}

func (o *Object) recordShift(room int) {
	m := o.ensureMeta()
	if m.shiftedCap != room {
		m.shiftedElems = 0
	}
	m.shiftedElems++
	m.shiftedCap = room - 1
}

// clipElems keeps the storage after the elements out of reach of later growth.
func (o *Object) clipElems() {
	old := ObjectElemRoom(o)
	if old != 0 && o.pinned&sharedTail == 0 {
		// An object without elements may share zeroTail, and a sharedTail array's template is already clipped.
		o.elemsCap = o.elemsLen
	}
	m := o.meta()
	switch {
	case m == nil:
	case m.shiftedCap == old:
		m.shiftedCap = ObjectElemRoom(o)
	default:
		m.shiftedElems, m.shiftedCap = 0, 0
	}
}

// pushElem appends v to the elements, which must have room for it.
func (o *Object) pushElem(v Value) {
	n := o.elemsLen
	o.elemsLen = n + 1
	o.valueElems()[n] = v
}

// removeLastElem removes the last of elems, the elements of o, which are its own. The storage
// keeps its size: see elemsOversized.
func (o *Object) removeLastElem(elems []Value) {
	if ValidateExec && (len(elems) != o.elemsLen || unsafe.Pointer(&elems[0]) != o.elemsData || o.pinned&sharedElems != 0) {
		panic("storage: removeLastElem with elements that are not the object's own")
	}
	n := len(elems) - 1
	clearLeft(&elems[n])
	o.elemsLen = n
}
