// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"strconv"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func newTestRealmPart() *RealmPart {
	sp := &Space{}
	SpaceInitPrimitiveShapes(sp)
	r := &RealmPart{Space: sp}
	r.shapes.object = SpaceNewShape(sp, nil, r, OrdinaryRoot)
	return r
}

func makeMixedObject(r *RealmPart, nElems, nSlots int) *Object {
	o := (&PropertyObject{
		kind:  KindObject,
		shape: r.shapes.object,
	}).Init()
	for range nElems {
		ObjectAppendElem(o, ObjectValue((&PropertyObject{kind: KindObject, shape: r.shapes.object}).Init()))
	}
	for i := range nSlots {
		k := r.Intern(wtf8.String("p" + strconv.Itoa(i)))
		v := ObjectValue((&PropertyObject{kind: KindObject, shape: r.shapes.object}).Init())
		o.shape = o.shape.With(k, FlagsData)
		ObjectAppendSlot(o, v)
	}
	return o
}

func assertAllZero(t *testing.T, label string, vals []Value) {
	t.Helper()
	for i, v := range vals {
		if v.o != nil || v.n != 0 {
			t.Fatalf("%s[%d] was not cleared after leaving shared backing array", label, i)
		}
	}
}

func TestSharedElemsSlotsPinnedOnCopy(t *testing.T) {
	r := newTestRealmPart()

	t.Run("CloneOrdinaryObject_large", func(t *testing.T) {
		src := makeMixedObject(r, 15, 15) // total = 30 > 24
		cloned, ok := RealmCloneOrdinaryObject(r, src)
		if !ok {
			t.Fatal("CloneOrdinaryObject returned false")
		}
		if cloned.pinned&(PinnedSlots|PinnedElems) != PinnedSlots|PinnedElems {
			t.Fatalf("Pinned = %#x, want PinnedSlots|PinnedElems set", cloned.pinned)
		}
		oldSlots := cloned.slotsSlice()
		oldElems := cloned.valueElems()
		// Growing slots must clear the abandoned slots half of the shared buffer.
		ObjectAppendSlot(cloned, Number(1))
		assertAllZero(t, "abandoned slots", oldSlots)
		// Growing elems must clear the abandoned elems half of the shared buffer.
		ObjectAppendElem(cloned, Number(2))
		assertAllZero(t, "abandoned elems", oldElems)
	})

	t.Run("CloneOrdinaryObject_inline24", func(t *testing.T) {
		src := makeMixedObject(r, 10, 10) // total = 20, in (16, 24]
		cloned, ok := RealmCloneOrdinaryObject(r, src)
		if !ok {
			t.Fatal("CloneOrdinaryObject returned false")
		}
		if cloned.pinned&(PinnedSlots|PinnedElems) != PinnedSlots|PinnedElems {
			t.Fatalf("Pinned = %#x, want PinnedSlots|PinnedElems set", cloned.pinned)
		}
		oldSlots := cloned.slotsSlice()
		oldElems := cloned.valueElems()
		ObjectAppendSlot(cloned, Number(1))
		assertAllZero(t, "abandoned slots", oldSlots)
		ObjectAppendElem(cloned, Number(2))
		assertAllZero(t, "abandoned elems", oldElems)
	})

	t.Run("TakeDataProperties_combined", func(t *testing.T) {
		src := makeMixedObject(r, 4, 8)
		dst := (&PropertyObject{
			kind:  KindObject,
			shape: r.shapes.object,
		}).Init()
		if !ObjectTakeDataProperties(dst, src) {
			t.Fatal("TakeDataProperties returned false")
		}
		if dst.pinned&(PinnedSlots|PinnedElems) != PinnedSlots|PinnedElems {
			t.Fatalf("Pinned = %#x, want PinnedSlots|PinnedElems set", dst.pinned)
		}
		oldSlots := dst.slotsSlice()
		oldElems := dst.valueElems()
		ObjectAppendSlot(dst, Number(1))
		assertAllZero(t, "abandoned slots", oldSlots)
		ObjectAppendElem(dst, Number(2))
		assertAllZero(t, "abandoned elems", oldElems)
	})

	t.Run("TakeDataProperties_withInlineSlots", func(t *testing.T) {
		src := makeMixedObject(r, 4, 8)
		dst := RealmNewEmptyObjectWithRoom(r, 2)
		if !ObjectTakeDataProperties(dst, src) {
			t.Fatal("TakeDataProperties returned false")
		}
		if dst.pinned&(PinnedSlots|PinnedElems) != PinnedSlots|PinnedElems {
			t.Fatalf("Pinned = %#x, want PinnedSlots|PinnedElems set", dst.pinned)
		}
		oldSlots := dst.slotsSlice()
		oldElems := dst.valueElems()
		ObjectAppendSlot(dst, Number(1))
		assertAllZero(t, "abandoned slots", oldSlots)
		ObjectAppendElem(dst, Number(2))
		assertAllZero(t, "abandoned elems", oldElems)
	})
}

func TestLeaveOverlapValidation(t *testing.T) {
	if !ValidateExec {
		t.Skip("requires -tags=ekumavalidate")
	}
	r := newTestRealmPart()

	t.Run("leaveSlots_panics_on_unpinned_overlap", func(t *testing.T) {
		o := (&PropertyObject{
			kind:  KindObject,
			shape: r.shapes.object,
		}).Init()
		buf := make([]Value, 6)
		buf[0] = Number(1)
		buf[3] = Number(2)
		// Deliberately attach overlapping unclipped slices without PinnedSlots.
		ObjectInitElems(o, buf[:3])
		ObjectInitSlots(o, buf[3:6])
		defer func() {
			if recover() == nil {
				t.Fatal("expected leaveSlots to panic on unpinned overlapping storage")
			}
		}()
		o.leaveSlots(o.slotsSlice())
	})

	t.Run("leaveElems_panics_on_unpinned_overlap", func(t *testing.T) {
		o := (&PropertyObject{
			kind:  KindObject,
			shape: r.shapes.object,
		}).Init()
		buf := make([]Value, 6)
		buf[0] = Number(1)
		buf[3] = Number(2)
		// Deliberately attach overlapping unclipped slices without PinnedElems.
		ObjectInitElems(o, buf[:3])
		ObjectInitSlots(o, buf[3:6])
		defer func() {
			if recover() == nil {
				t.Fatal("expected leaveElems to panic on unpinned overlapping storage")
			}
		}()
		o.leaveElems(o.valueElems())
	})
}
