// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestArrayBuilderPromotionStates(t *testing.T) {
	r := newTestRealmPart()
	r.shapes.array = SpaceNewShape(r.Space, nil, r, OrdinaryRoot)

	t.Run("room0_ints_promote_to_nums_then_ints", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 0)
		for i := range 200 {
			b.Append(Number(float64(i)))
			if i == packElemsThreshold && b.kind != itemsNums {
				t.Fatalf("at %d: kind = %d, want itemsNums", i, b.kind)
			}
			if i == packedIntThreshold && b.kind != itemsInts {
				t.Fatalf("at %d: kind = %d, want itemsInts", i, b.kind)
			}
		}
		a := b.Array(200)
		if !a.isPackedInts() {
			t.Fatalf("final array is not PackedInts")
		}
	})

	t.Run("room8_exact_128_ints_compact_on_Array", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 8)
		for i := range packedIntThreshold {
			b.Append(Number(float64(i)))
		}
		a := b.Array(packedIntThreshold)
		if !a.isPackedInts() {
			t.Fatalf("exact 128 ints array is not PackedInts")
		}
	})

	t.Run("room100_150_ints_compact_on_Array", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 100)
		for i := range 150 {
			b.Append(Number(float64(i)))
		}
		a := b.Array(150)
		if !a.isPackedInts() {
			t.Fatalf("room=100, n=150 ints array is not PackedInts")
		}
	})

	t.Run("room8_non_number_marks_noPromote", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 8)
		for i := range 10 {
			b.Append(Number(float64(i)))
		}
		b.Append(Undefined)
		for i := 11; i < 40; i++ {
			b.Append(Number(float64(i)))
		}
		if b.kind != itemsBoxed || !b.noPromote {
			t.Fatalf("kind=%d noPromote=%t, want itemsBoxed/true", b.kind, b.noPromote)
		}
		a := b.Array(40)
		if a.isPacked() {
			t.Fatalf("mixed array is unexpectedly packed")
		}
	})

	t.Run("room8_neg_zero_marks_noPromote_in_nums", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 8)
		for i := range 200 {
			if i == 20 {
				b.Append(Number(math.Copysign(0, -1)))
			} else {
				b.Append(Number(float64(i)))
			}
		}
		if b.kind != itemsNums || !b.noPromote {
			t.Fatalf("kind=%d noPromote=%t, want itemsNums/true", b.kind, b.noPromote)
		}
		a := b.Array(200)
		if !a.isPackedNums() {
			t.Fatalf("array with -0 is not PackedNums")
		}
		v, ok := Element(a, 20)
		if !ok || math.Float64bits(v.Number()) != math.Float64bits(math.Copysign(0, -1)) {
			t.Fatalf("Element(20) = %v (ok=%t), want -0", v.Number(), ok)
		}
	})

	t.Run("ArrayWithRoom_after_promotion", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 8)
		for i := range 200 {
			b.Append(Number(float64(i)))
		}
		a := b.ArrayWithRoom(300)
		if a.length != 300 || ObjectElemCount(a) != 200 {
			t.Fatalf("length=%d elemCount=%d, want 300/200", a.length, ObjectElemCount(a))
		}
	})

	t.Run("boxed_noPromote_oversized_shrinks", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 4096)
		b.Append(Undefined)
		for i := 1; i < 10; i++ {
			b.Append(Number(float64(i)))
		}
		if b.kind != itemsBoxed || !b.noPromote {
			t.Fatalf("kind=%d noPromote=%t, want itemsBoxed/true", b.kind, b.noPromote)
		}
		a := b.Array(10)
		if a.length != 10 || ObjectElemCount(a) != 10 {
			t.Fatalf("length=%d elemCount=%d, want 10/10", a.length, ObjectElemCount(a))
		}
		if ObjectElemRoom(a) != 10 {
			t.Fatalf("ElemRoom() = %d, want 10 (shrunk from 4096)", ObjectElemRoom(a))
		}
	})

	t.Run("small_itemsInts_and_itemsNums_inline_single_alloc", func(t *testing.T) {
		for _, kind := range []itemsStorage{itemsInts, itemsNums} {
			b := RealmNewArrayBuilder(r, 200)
			if kind == itemsInts {
				for i := range 5 {
					b.Append(Number(float64(i)))
				}
			} else {
				b.Append(Number(1.5))
				b.Append(Number(2.5))
				b.Append(Number(3.5))
			}
			a := b.Array(uint32(b.room*0 + map[itemsStorage]int{itemsInts: 5, itemsNums: 3}[kind]))
			if a.isPacked() {
				t.Fatalf("kind=%d: small array unexpectedly packed", kind)
			}
			if a.pinned&PinnedElems == 0 {
				t.Fatalf("kind=%d: small array does not use inline pinned elems", kind)
			}
		}
	})
}

func newTestArrayRealm() *RealmPart {
	r := newTestRealmPart()
	objProto := NewObject(SpaceNewShape(r.Space, nil, r, OrdinaryRoot))
	arrProto := NewArray(SpaceNewShape(r.Space, objProto, r, OrdinaryRoot), nil)
	r.SetIntrinsic(IntrinsicObjectPrototype, objProto)
	r.SetIntrinsic(IntrinsicArrayPrototype, arrProto)
	r.shapes.array = SpaceNewShape(r.Space, arrProto, r, OrdinaryRoot)
	return r
}

func TestPrependElementsPacked(t *testing.T) {
	r := newTestArrayRealm()

	makePackedInts := func(n int) *Object {
		ints := make([]int32, n)
		for i := range ints {
			ints[i] = int32(i)
		}
		return r.newPackedIntArray(ints)
	}
	makePackedNums := func(n int) *Object {
		nums := make([]float64, n)
		for i := range nums {
			nums[i] = float64(i) + 0.5
		}
		return r.newPackedNumArray(nums)
	}

	t.Run("packedInts_prepend_ints_stays_packedInts", func(t *testing.T) {
		a := makePackedInts(200)
		n, ok := RealmPrependElements(r, a, []Value{Number(-2), Number(-1)})
		if !ok || n != 202 || !a.isPackedInts() {
			t.Fatalf("ok=%t n=%d packedInts=%t", ok, n, a.isPackedInts())
		}
		v0, _ := Element(a, 0)
		v2, _ := Element(a, 2)
		if v0.Number() != -2 || v2.Number() != 0 {
			t.Fatalf("elems[0]=%v elems[2]=%v, want -2, 0", v0.Number(), v2.Number())
		}
	})

	t.Run("packedInts_prepend_empty_stays_packedInts", func(t *testing.T) {
		a := makePackedInts(200)
		n, ok := RealmPrependElements(r, a, nil)
		if !ok || n != 200 || !a.isPackedInts() {
			t.Fatalf("ok=%t n=%d packedInts=%t", ok, n, a.isPackedInts())
		}
	})

	t.Run("packedInts_prepend_negZero_widens_to_packedNums", func(t *testing.T) {
		a := makePackedInts(200)
		negZero := math.Copysign(0, -1)
		n, ok := RealmPrependElements(r, a, []Value{Number(negZero)})
		if !ok || n != 201 || !a.isPackedNums() {
			t.Fatalf("ok=%t n=%d packedNums=%t", ok, n, a.isPackedNums())
		}
		v0, _ := Element(a, 0)
		if math.Float64bits(v0.Number()) != math.Float64bits(negZero) {
			t.Fatalf("elems[0] = %v, want -0", v0.Number())
		}
	})

	t.Run("packedInts_prepend_boxed_unpacks", func(t *testing.T) {
		a := makePackedInts(200)
		n, ok := RealmPrependElements(r, a, []Value{Undefined})
		if !ok || n != 201 || a.isPacked() {
			t.Fatalf("ok=%t n=%d packed=%t", ok, n, a.isPacked())
		}
		if v0, _ := Element(a, 0); !v0.IsUndefined() {
			t.Fatalf("elems[0] = %v, want undefined", v0)
		}
	})

	t.Run("packedNums_prepend_nums_stays_packedNums", func(t *testing.T) {
		a := makePackedNums(200)
		n, ok := RealmPrependElements(r, a, []Value{Number(1.25), Number(2.25)})
		if !ok || n != 202 || !a.isPackedNums() {
			t.Fatalf("ok=%t n=%d packedNums=%t", ok, n, a.isPackedNums())
		}
	})

	t.Run("packedNums_prepend_boxed_unpacks", func(t *testing.T) {
		a := makePackedNums(200)
		n, ok := RealmPrependElements(r, a, []Value{True})
		if !ok || n != 201 || a.isPacked() {
			t.Fatalf("ok=%t n=%d packed=%t", ok, n, a.isPacked())
		}
	})

	t.Run("shared_packedNums_does_not_mutate_template", func(t *testing.T) {
		run := []Value{Number(1), Number(2), Number(3)}
		a1 := RealmNewArrayOfConstants(r, run)
		a2 := RealmNewArrayOfConstants(r, run)
		if a1.pinned&sharedElems == 0 || !a1.isPackedNums() {
			t.Fatalf("expected shared PackedNums, pinned=%v", a1.pinned)
		}
		n, ok := RealmPrependElements(r, a1, []Value{Number(0)})
		if !ok || n != 4 || !a1.isPackedNums() {
			t.Fatalf("ok=%t n=%d packedNums=%t", ok, n, a1.isPackedNums())
		}
		if a2.length != 3 {
			t.Fatalf("a2.length = %d, want 3", a2.length)
		}
		if v0, _ := Element(a2, 0); v0.Number() != 1 {
			t.Fatalf("a2[0] = %v, want 1", v0.Number())
		}
	})

	t.Run("shared_packedNums_newTail_preserves_elements", func(t *testing.T) {
		run := []Value{Number(1.5), Number(2.5), Number(3.5)}
		a := RealmNewArrayOfConstants(r, run)
		if a.pinned&sharedTail == 0 || !a.isPackedNums() {
			t.Fatalf("expected sharedTail and packedNums, pinned=%v", a.pinned)
		}
		a.SetHostData("tag")
		if a.pinned&sharedTail != 0 {
			t.Errorf("sharedTail still set after SetHostData")
		}
		if !a.isPackedNums() {
			t.Errorf("packedNums cleared after SetHostData")
		}
		for i, want := range []float64{1.5, 2.5, 3.5} {
			if got, ok := Element(a, int64(i)); !ok || got.Number() != want {
				t.Errorf("a[%d] = (%v, %v), want (%v, true)", i, got, ok, want)
			}
		}
	})
}

func TestAppendElementsOfPackedPreservation(t *testing.T) {
	r := newTestArrayRealm()

	makePackedInts := func(n int) *Object {
		ints := make([]int32, n)
		for i := range ints {
			ints[i] = int32(i)
		}
		return r.newPackedIntArray(ints)
	}
	makePackedNums := func(n int) *Object {
		nums := make([]float64, n)
		for i := range nums {
			nums[i] = float64(i) + 0.5
		}
		return r.newPackedNumArray(nums)
	}

	t.Run("boxed_int_dst_plus_packedInts_src_promotes_and_keeps_src_packed", func(t *testing.T) {
		dst := NewArray(r.shapes.array, []Value{Number(10), Number(20)})
		src := makePackedInts(200)
		if !RealmAppendElementsOf(r, dst, 2, src) {
			t.Fatal("AppendElementsOf returned false")
		}
		if !dst.isPackedInts() || dst.length != 202 {
			t.Fatalf("dst packedInts=%t len=%d, want true/202", dst.isPackedInts(), dst.length)
		}
		if !src.isPackedInts() {
			t.Fatal("src was unexpectedly unpacked")
		}
	})

	t.Run("boxed_mixed_dst_plus_packedInts_src_keeps_src_packed", func(t *testing.T) {
		dst := NewArray(r.shapes.array, []Value{Undefined, True})
		src := makePackedInts(200)
		if !RealmAppendElementsOf(r, dst, 2, src) {
			t.Fatal("AppendElementsOf returned false")
		}
		if dst.isPacked() || dst.length != 202 {
			t.Fatalf("dst packed=%t len=%d, want false/202", dst.isPacked(), dst.length)
		}
		if !src.isPackedInts() {
			t.Fatal("src was unexpectedly unpacked")
		}
		if v2, _ := Element(dst, 2); v2.Number() != 0 {
			t.Fatalf("dst[2] = %v, want 0", v2)
		}
	})

	t.Run("boxed_num_dst_plus_packedNums_src_promotes_and_keeps_src_packed", func(t *testing.T) {
		dst := NewArray(r.shapes.array, []Value{Number(1), Number(2)})
		src := makePackedNums(200)
		if !RealmAppendElementsOf(r, dst, 2, src) {
			t.Fatal("AppendElementsOf returned false")
		}
		if !dst.isPackedNums() || dst.length != 202 {
			t.Fatalf("dst packedNums=%t len=%d, want true/202", dst.isPackedNums(), dst.length)
		}
		if !src.isPackedNums() {
			t.Fatal("src was unexpectedly unpacked")
		}
	})

	t.Run("packedInts_dst_plus_boxed_int_src_stays_packedInts", func(t *testing.T) {
		dst := makePackedInts(200)
		src := NewArray(r.shapes.array, []Value{Number(1000), Number(1001)})
		if !RealmAppendElementsOf(r, dst, 200, src) {
			t.Fatal("AppendElementsOf returned false")
		}
		if !dst.isPackedInts() || dst.length != 202 {
			t.Fatalf("dst packedInts=%t len=%d, want true/202", dst.isPackedInts(), dst.length)
		}
	})
}

func TestRemoveFirstElementInPlace(t *testing.T) {
	r := newTestArrayRealm()

	t.Run("empty_array_returns_undefined", func(t *testing.T) {
		a := NewArray(r.shapes.array, nil)
		v, ok := ObjectRemoveFirstElementInPlace(a)
		if !ok || !v.IsUndefined() || a.length != 0 {
			t.Fatalf("v=%v ok=%t len=%d", v, ok, a.length)
		}
	})

	t.Run("shared_elems_declined_in_place", func(t *testing.T) {
		run := []Value{Number(1), Number(2), Number(3)}
		a := RealmNewArrayOfConstants(r, run)
		if _, ok := ObjectRemoveFirstElementInPlace(a); ok {
			t.Fatal("expected RemoveFirstElementInPlace to decline SharedElems")
		}
		v, ok := a.RemoveFirstElement()
		if !ok || v.Number() != 1 || a.length != 2 {
			t.Fatalf("RemoveFirstElement: v=%v ok=%t len=%d", v, ok, a.length)
		}
	})

	t.Run("oversized_declined_in_place", func(t *testing.T) {
		ints := make([]int32, 16, 128)
		a := r.newPackedIntArray(ints)
		if _, ok := ObjectRemoveFirstElementInPlace(a); ok {
			t.Fatal("expected RemoveFirstElementInPlace to decline oversized array")
		}
		if _, ok := a.RemoveFirstElement(); !ok {
			t.Fatal("expected RemoveFirstElement to succeed and shrink")
		}
		if ObjectElemsStorage(a) >= 128 {
			t.Fatalf("expected storage to shrink, got %d", ObjectElemsStorage(a))
		}
	})
}

func TestJoinPackedNumbers(t *testing.T) {
	r := newTestArrayRealm()

	t.Run("packedInts", func(t *testing.T) {
		ints := make([]int32, 200)
		for i := range ints {
			ints[i] = int32(i - 5)
		}
		a := r.newPackedIntArray(ints)
		v, res := RealmJoinStrings(r, a, 200, ",")
		if res != FastOK || !v.IsString() {
			t.Fatalf("JoinStrings packedInts failed: res=%v", res)
		}
		if !v.IsASCII() {
			t.Fatal("joined packedInts string missing ASCII flag")
		}
		if got := string(v.String()); got[:15] != "-5,-4,-3,-2,-1," {
			t.Fatalf("unexpected prefix: %q", got[:15])
		}
	})

	t.Run("packedNums_special_values", func(t *testing.T) {
		a := r.newPackedNumArray([]float64{math.Copysign(0, -1), 1.5, math.NaN(), math.Inf(1), math.Inf(-1)})
		v, res := RealmJoinStrings(r, a, 5, "|")
		if res != FastOK || string(v.String()) != "0|1.5|NaN|Infinity|-Infinity" {
			t.Fatalf("got %q res=%v", v.String(), res)
		}
		if !v.IsASCII() {
			t.Fatal("joined packedNums string missing ASCII flag")
		}
	})

	t.Run("empty_packed", func(t *testing.T) {
		a := r.newPackedIntArray(nil)
		v, res := RealmJoinStrings(r, a, 0, ",")
		if res != FastOK || string(v.String()) != "" {
			t.Fatalf("got %q res=%v", v.String(), res)
		}
	})

	t.Run("non_ascii_sep_declined", func(t *testing.T) {
		a := r.newPackedIntArray([]int32{1, 2, 3})
		if _, res := RealmJoinStrings(r, a, 3, "・"); res != FastDeclined {
			t.Fatalf("expected non-ASCII sep to decline: res=%v", res)
		}
	})

	t.Run("string_overflow", func(t *testing.T) {
		chunk := RealmNewASCIIString(r, wtf8.String(strings.Repeat("a", 1<<16)))
		count := limits.MaxStringLength/(1<<16) + 1
		elems := make([]Value, count)
		for i := range elems {
			elems[i] = chunk
		}
		a := r.NewArray(elems)
		_, res := RealmJoinStrings(r, a, int64(count), "")
		if res != FastOverflow {
			t.Errorf("JoinStrings overflow: got res=%v, want FastOverflow", res)
		}
	})

	t.Run("mixed_and_non_ascii_overflow", func(t *testing.T) {
		chunk := RealmNewASCIIString(r, wtf8.String(strings.Repeat("a", 1<<16)))
		count := limits.MaxStringLength/(1<<16) + 2

		makeElems := func() []Value {
			elems := make([]Value, count)
			for i := range elems {
				elems[i] = chunk
			}
			return elems
		}

		// One number among strings.
		e1 := makeElems()
		e1[5] = Number(1.5)
		if !RealmJoinWouldOverflowFrom(r, r.NewArray(e1), int64(count), 0, 0, "") {
			t.Errorf("mixed number overflow: got false, want true")
		}

		// One non-ASCII element.
		e2 := makeElems()
		e2[5] = r.NewString("éééééééé")
		if !RealmJoinWouldOverflowFrom(r, r.NewArray(e2), int64(count), 0, 0, "") {
			t.Errorf("non-ASCII element overflow: got false, want true")
		}

		// Non-ASCII separator.
		e3 := makeElems()
		if !RealmJoinWouldOverflowFrom(r, r.NewArray(e3), int64(count), 0, 0, "é") {
			t.Errorf("non-ASCII sep overflow: got false, want true")
		}

		// Object before overflow must decline so toString runs in index order.
		e4 := makeElems()
		e4[5] = ObjectValue(NewObject(r.shapes.object))
		if RealmJoinWouldOverflowFrom(r, r.NewArray(e4), int64(count), 0, 0, "") {
			t.Errorf("object before overflow: got true, want false")
		}
		// Once past the object, continuing from index 6 reports overflow.
		if !RealmJoinWouldOverflowFrom(r, r.NewArray(e4), int64(count), 6, 5*(1<<16), "") {
			t.Errorf("after object overflow: got false, want true")
		}
	})

	t.Run("interruption_polled", func(t *testing.T) {
		r2 := newTestArrayRealm()
		cause := errors.New("cancelled")
		PollerSetInterruptCause(&r2.Poller, &cause)
		PollerSetInterrupted(&r2.Poller, true)
		a := r2.newPackedIntArray(make([]int32, 2*poll.Interval))
		defer func() {
			rec := recover()
			sig, ok := rec.(*InterruptSignal)
			if !ok || sig.Cause != cause {
				t.Fatalf("recover = %#v, want InterruptSignal(%v)", rec, cause)
			}
		}()
		_, _ = RealmJoinStrings(r2, a, int64(2*poll.Interval), ",")
		t.Fatal("JoinStrings did not poll for interruption")
	})
}

func TestArrayBuilderAppendElementsOf(t *testing.T) {
	r := newTestArrayRealm()

	t.Run("nil_and_holey_declined", func(t *testing.T) {
		b := RealmNewArrayBuilder(r, 8)
		if b.AppendElementsOf(nil) {
			t.Error("expected nil to return false")
		}
		holey := NewArray(r.shapes.array, []Value{Number(1), Hole, Number(3)})
		if b.AppendElementsOf(holey) {
			t.Error("expected holey array to return false")
		}
	})
}

func TestAppendPackedJSONNumbersOverflow(t *testing.T) {
	r := newTestArrayRealm()

	t.Run("upfront_overflow", func(t *testing.T) {
		a := r.newPackedIntArray([]int32{1, 2, 3, 4})
		_, res := r.appendPackedJSONNumbers([]byte{'['}, a, 4, 7)
		if res != FastOverflow {
			t.Errorf("res=%v, want FastOverflow", res)
		}
	})

	t.Run("in_loop_overflow", func(t *testing.T) {
		a := r.newPackedIntArray([]int32{1000, 2000, 3000})
		_, res := r.appendPackedJSONNumbers([]byte{'['}, a, 3, 10)
		if res != FastOverflow {
			t.Errorf("res=%v, want FastOverflow", res)
		}
	})

	t.Run("length_mismatch_declined", func(t *testing.T) {
		a := r.newPackedIntArray([]int32{1, 2})
		_, res := RealmAppendPackedJSONNumbers(r, nil, a, 3)
		if res != FastDeclined {
			t.Errorf("res=%v, want FastDeclined", res)
		}
	})
}

func TestCopyElementsReversedAndSplicedShort(t *testing.T) {
	r := newTestArrayRealm()

	holey := NewArray(r.shapes.array, []Value{Number(1), Hole, Number(3)})
	if _, ok := RealmCopyElementsReversed(r, holey); ok {
		t.Error("expected holey CopyElementsReversed to return false")
	}
	if _, ok := RealmCopyElementsSpliced(r, holey, 3, 0, 0, []Value{Number(0)}); ok {
		t.Error("expected holey CopyElementsSpliced to return false")
	}
}

func TestCopyElementsReversedBoxedLarge(t *testing.T) {
	t.Run("dense_above_inline_cutoff", func(t *testing.T) {
		r := newTestArrayRealm()
		n := MaxInlineObjectValues + 8
		elems := make([]Value, n)
		for i := range elems {
			if i%2 == 0 {
				elems[i] = r.NewString(wtf8.String("element-0" + strings.Repeat("x", i)))
			} else {
				elems[i] = ObjectValue(NewObject(r.shapes.object))
			}
		}
		src := r.NewArray(elems)
		if src.isPacked() {
			t.Fatalf("expected boxed array")
		}
		rev, ok := RealmCopyElementsReversed(r, src)
		if !ok || rev == nil {
			t.Fatalf("CopyElementsReversed returned ok=%t, want true", ok)
		}
		if ObjectElemCount(rev) != n {
			t.Fatalf("ElemCount = %d, want %d", ObjectElemCount(rev), n)
		}
		for i := range n {
			got, ok := Element(rev, int64(i))
			want := elems[n-1-i]
			if !ok || !IsStrictlyEqual(nil, got, want) {
				t.Errorf("rev[%d] = %v (ok=%t), want %v", i, got, ok, want)
				break
			}
		}
	})

	t.Run("holey_above_inline_cutoff_declined", func(t *testing.T) {
		r := newTestArrayRealm()
		n := MaxInlineObjectValues + 8
		elems := make([]Value, n)
		for i := range elems {
			elems[i] = Undefined
		}
		elems[n-2] = Hole
		src := NewArray(r.shapes.array, elems)
		if rev, ok := RealmCopyElementsReversed(r, src); ok || rev != nil {
			t.Errorf("CopyElementsReversed(holey) = (%v, %t), want (nil, false)", rev, ok)
		}
	})

	t.Run("exceeds_max_value_slice_len_declined", func(t *testing.T) {
		r := newTestArrayRealm()
		n := MaxInlineObjectValues + 4
		elems := make([]Value, n)
		for i := range elems {
			elems[i] = Undefined
		}
		src := NewArray(r.shapes.array, elems)
		prev := SetMaxValueSliceLen(int64(n - 1))
		defer SetMaxValueSliceLen(prev)
		if rev, ok := RealmCopyElementsReversed(r, src); ok || rev != nil {
			t.Errorf("CopyElementsReversed above limit = (%v, %t), want (nil, false)", rev, ok)
		}
	})

	t.Run("above_poll_interval_and_interruption", func(t *testing.T) {
		r := newTestArrayRealm()
		n := poll.Interval + 7
		elems := make([]Value, n)
		for i := range elems {
			if i%2 == 0 {
				elems[i] = Bool(true)
			} else {
				elems[i] = Number(float64(i))
			}
		}
		src := NewArray(r.shapes.array, elems)
		rev, ok := RealmCopyElementsReversed(r, src)
		if !ok || rev == nil {
			t.Fatalf("CopyElementsReversed(>poll.Interval) returned ok=%t, want true", ok)
		}
		for _, idx := range []int{0, 1, poll.Interval - 1, poll.Interval, n - 1} {
			got, ok := Element(rev, int64(idx))
			want := elems[n-1-idx]
			if !ok || !IsStrictlyEqual(nil, got, want) {
				t.Errorf("rev[%d] = %v (ok=%t), want %v", idx, got, ok, want)
			}
		}

		cause := errors.New("cancelled")
		PollerSetInterruptCause(&r.Poller, &cause)
		PollerSetInterrupted(&r.Poller, true)
		func() {
			defer func() {
				if _, ok := recover().(*InterruptSignal); !ok {
					t.Error("CopyElementsReversed was not interrupted")
				}
			}()
			RealmCopyElementsReversed(r, src)
		}()
	})
}
