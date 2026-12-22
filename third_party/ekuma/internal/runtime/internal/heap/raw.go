// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import "unsafe"

// Raw gives access to the property storage of an object without the checks of the property
// operations. Only the interpreter loop uses it.
type Raw struct {
	o *Object
}

// ObjectRaw returns the raw access to o.
func ObjectRaw(o *Object) Raw {
	return Raw{o: o}
}

// ElemsShared reports whether the elements are shared with other arrays, so that storing one
// needs the property operations.
func (r Raw) ElemsShared() bool {
	return r.o.pinned&sharedElems != 0
}

// BoxedElemCount returns the number of boxed elements, or 0 for packed arrays.
func (r Raw) BoxedElemCount() int {
	if r.o.pinned&packedMask != 0 {
		return 0
	}
	return r.o.elemsLen
}

// BoxedElemRoom returns the capacity of the boxed elements, or 0 for packed arrays.
func (r Raw) BoxedElemRoom() int {
	if r.o.pinned&packedMask != 0 {
		return 0
	}
	return r.o.elemsCap
}

// Elem returns the element i, which can be a hole.
func (r Raw) Elem(i int) Value {
	if ValidateExec && (r.o.pinned&packedMask != 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: reading boxed element on a packed array or out of range")
	}
	return *(*Value)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(Value{})))
}

// ElemRef returns a pointer to the boxed element i.
func (r Raw) ElemRef(i int) *Value {
	if ValidateExec && (r.o.pinned&packedMask != 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: referencing boxed element on a packed array or out of range")
	}
	return (*Value)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(Value{})))
}

// SetElem makes v the element i.
func (r Raw) SetElem(i int, v Value) {
	if ValidateExec && (r.o.pinned&packedMask != 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: writing boxed element on a packed array or out of range")
	}
	*(*Value)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(Value{}))) = v
}

// ExtendElems makes the first n values of the storage of the elements the elements. The storage
// must have room for them, and the caller must store each new element before reading it.
func (r Raw) ExtendElems(n int) {
	if ValidateExec && (r.o.pinned&packedMask != 0 || uint(n) > uint(r.o.elemsCap)) {
		panic("storage: extending boxed storage on a packed array")
	}
	r.o.elemsLen = n
}

// ArrayPacking reports whether o uses packed, packed-int, or packed-number element storage.
func ArrayPacking(o *Object) (bool, bool, bool) {
	return o.pinned&packedMask != 0, o.pinned&packedInts != 0, o.pinned&packedNums != 0
}

// IsPacked reports whether the object holds packed numeric elements (float64 or int32).
func (r Raw) IsPacked() bool {
	return r.o.pinned&packedMask != 0
}

// IsPackedNums reports whether the object holds packed float64 elements.
func (r Raw) IsPackedNums() bool {
	return r.o.pinned&packedNums != 0
}

// HasWritableNums reports whether r's packed float64 elements can be written directly.
func (r Raw) HasWritableNums() bool {
	return r.o.pinned&(packedNums|sharedElems) == packedNums
}

// IsPackedInts reports whether the object holds packed int32 elements.
func (r Raw) IsPackedInts() bool {
	return r.o.pinned&packedInts != 0
}

// NumCount returns the number of packed numeric elements.
func (r Raw) NumCount() int {
	if r.o.pinned&packedMask == 0 {
		return 0
	}
	return r.o.elemsLen
}

// NumRoom returns the capacity of the packed numeric elements.
func (r Raw) NumRoom() int {
	if r.o.pinned&packedMask == 0 {
		return 0
	}
	return r.o.elemsCap
}

// Nums returns the packed float64 elements, clipped to their length, which the caller must not change.
func (r Raw) Nums() []float64 {
	if ValidateExec && !ObjectHasProperties(r.o) && (r.o.elemsLen != 0 || r.o.elemsCap != 0) {
		panic("storage: Raw.Nums on non-object")
	}
	if r.o.pinned&packedNums == 0 {
		return nil
	}
	return unsafe.Slice((*float64)(r.o.elemsData), r.o.elemsLen)
}

// Num returns the packed float64 element at i.
func (r Raw) Num(i int) float64 {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedNums == 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: reading packed element on a boxed array or out of range")
	}
	return *(*float64)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(float64(0))))
}

// SetNum sets the packed float64 element at i.
func (r Raw) SetNum(i int, n float64) {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedNums == 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: writing packed element on a boxed array or out of range")
	}
	*(*float64)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(float64(0)))) = n
}

// ExtendNums sets the number of packed float64 elements within their existing capacity.
func (r Raw) ExtendNums(n int) {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedNums == 0 || uint(n) > uint(r.o.elemsCap)) {
		panic("storage: extending packed storage on a boxed array or non-object")
	}
	r.o.elemsLen = n
}

// Ints returns the packed int32 elements, clipped to their length, which the caller must not change.
func (r Raw) Ints() []int32 {
	if ValidateExec && !ObjectHasProperties(r.o) && (r.o.elemsLen != 0 || r.o.elemsCap != 0) {
		panic("storage: Raw.Ints on non-object")
	}
	if r.o.pinned&packedInts == 0 {
		return nil
	}
	return unsafe.Slice((*int32)(r.o.elemsData), r.o.elemsLen)
}

// Int returns the packed int32 element at i.
func (r Raw) Int(i int) int32 {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedInts == 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: reading packed int element on a non-int array or out of range")
	}
	return *(*int32)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(int32(0))))
}

// SetInt sets the packed int32 element at i.
func (r Raw) SetInt(i int, v int32) {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedInts == 0 || uint(i) >= uint(r.o.elemsLen)) {
		panic("storage: writing packed int element on a non-int array or out of range")
	}
	*(*int32)(unsafe.Add(r.o.elemsData, uintptr(i)*unsafe.Sizeof(int32(0)))) = v
}

// ExtendInts sets the number of packed int32 elements within their existing capacity.
func (r Raw) ExtendInts(n int) {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.pinned&packedInts == 0 || uint(n) > uint(r.o.elemsCap)) {
		panic("storage: extending packed int storage on a non-int array or non-object")
	}
	r.o.elemsLen = n
}

// SlotCount returns the number of slots. Only meaningful on non-array, non-overflowed objects
// when checked against [Raw.SlotRoom].
func (r Raw) SlotCount() int {
	if ValidateExec && (!ObjectHasProperties(r.o) || r.o.kind == KindArray) {
		panic("storage: Raw.SlotCount on array or non-object")
	}
	return int(uint16(r.o.length))
}

// SlotRoom returns how many slots the storage of the slots has room for, or 0 for arrays and
// objects with overflowed slot capacity so the fast path falls back to the slow path.
func (r Raw) SlotRoom() int {
	if r.o.kind == KindArray {
		return 0
	}
	return int(r.o.length >> 16)
}

// Slot returns the value of the slot i.
func (r Raw) Slot(i int) Value {
	return *r.o.slotAt(i)
}

// SlotRef returns a pointer to the slot i, which the caller may update in place only when the
// slot is known to hold a writable own data property.
func (r Raw) SlotRef(i int) *Value {
	return r.o.slotAt(i)
}

// SetSlot makes v the value of the slot i.
func (r Raw) SetSlot(i int, v Value) {
	*r.o.slotAt(i) = v
}

// ExtendSlots makes the first n values of the storage of the slots the slots. The storage must
// have room for them.
func (r Raw) ExtendSlots(n int) {
	if ValidateExec && (r.o.kind == KindArray || r.o.length == slotCapOverflow || n > int(r.o.length>>16)) {
		panic("storage: ExtendSlots on array or full/overflowed slots")
	}
	r.o.length = (r.o.length & 0xffff0000) | uint32(n)
}

// TailBuf returns the underlying buffer of a tail builder string, or nil.
func (r Raw) TailBuf() *StringBuf {
	return r.o.tailBuf()
}

// DequeBuf returns the underlying buffer of a double-ended builder string, or nil.
func (r Raw) DequeBuf() *DequeBuf {
	return r.o.dequeBuf()
}

// SetBufText updates the text of an exclusive ASCII tail builder string to sb's current contents.
func (r Raw) SetBufText(sb *StringBuf) {
	if ValidateExec {
		r.o.checkSetBufText(sb)
	}
	r.o.setBufText(sb)
}

// SetDequeText updates the text of an exclusive ASCII deque builder string to d's current contents.
func (r Raw) SetDequeText(d *DequeBuf) {
	if ValidateExec {
		r.o.checkSetDequeText(d)
	}
	r.o.setDequeText(d)
}

// SetShape makes s the shape.
func (r Raw) SetShape(s *Shape) {
	if ValidateExec && r.o.kind == KindArray && r.o.slots != nil {
		if m := r.o.meta(); m == nil || m.slotCap == 0 {
			if shapeSlotCount(r.o.shape) != shapeSlotCount(s) {
				panic("storage: SetShape on array with unrecorded slot metadata")
			}
		}
	}
	r.o.shape = s
}

// Ext returns the raw internal state of o without unwrapping side metadata.
func (r Raw) Ext() any {
	return r.o.ext
}

// SetLength makes n the length of an array.
func (r Raw) SetLength(n uint32) {
	if ValidateExec && r.o.kind != KindArray {
		panic("storage: SetLength on a non-array")
	}
	r.o.length = n
}
