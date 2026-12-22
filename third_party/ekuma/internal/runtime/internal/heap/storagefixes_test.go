// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestMaterializeUsesOwnerRealm(t *testing.T) {
	realmA, realmB := heap.NewTestTwoRealms()
	fnB := heap.NewLazyNativeFuncForTest(realmB, "crossRealmFnName", 2)

	// Materialize fnB from realmA; shape transitions and shared strings must stay in realmB.
	heap.RealmMaterialize(realmA, fnB)

	if got := heap.ShapeRealm(fnB); got != realmB {
		t.Errorf("ShapeRealm after Materialize from realmA = %p, want realmB (%p)", got, realmB)
	}
	if got := heap.InternedCountForTest(realmA); got != 0 {
		t.Errorf("realmA interned count = %d, want 0", got)
	}
}

func TestShrinkPrivateClearsPinnedOldSlots(t *testing.T) {
	r := heap.NewTestArrayRealm()
	o := heap.NewObject(heap.RealmObjectShape(r))
	heap.ObjectMakePrivate(o)

	n := heap.MinPrivateShrinkCap
	keys := make([]*heap.Object, n)
	for i := range n {
		k := r.Intern(wtf8.String("k" + strconv.Itoa(i)))
		keys[i] = k
		heap.SpaceAdd(r.Space, o, k, heap.ObjectValue(heap.NewObject(heap.RealmObjectShape(r))), heap.FlagsData)
	}

	oldBacking := heap.PinSlotsForTest(o)

	// Delete enough properties to trigger shrinkPrivate.
	for i := range n {
		heap.SpaceDeletePlainNamed(r.Space, o, keys[i])
	}

	for i, v := range oldBacking {
		if v.IsObject() {
			t.Errorf("oldBacking[%d] still holds object reference after shrinkPrivate", i)
			break
		}
	}
}

func TestSkipHolesAboveMaxArrayIndex(t *testing.T) {
	r := heap.NewTestArrayRealm()
	a := r.NewArray([]heap.Value{heap.Number(0)})
	// Make the array sparse with an index property at 0.
	heap.RealmReplaceOwn(r, a, heap.IndexKey(0), heap.Number(1), heap.FlagEnumerable)
	if _, sparse := heap.ElemsLenAndSparseForTest(a); !sparse {
		t.Fatal("expected sparse array")
	}

	const aboveMax = int64(heap.MaxArrayIndex) + 1 // 2^32 - 1
	const wrapZero = int64(1) << 32                // uint32(wrapZero) == 0

	if got := heap.RealmSkipHoles(r, a, wrapZero, wrapZero+10); got != wrapZero {
		t.Errorf("SkipHoles(i=1<<32) = %d, want %d", got, wrapZero)
	}
	if got := heap.RealmSkipHoles(r, a, aboveMax, aboveMax+10); got != aboveMax {
		t.Errorf("SkipHoles(i=MaxArrayIndex+1) = %d, want %d", got, aboveMax)
	}
	// Starting past index 0 with end > MaxArrayIndex+1 must stop at MaxArrayIndex+1.
	if got := heap.RealmSkipHoles(r, a, 1, wrapZero+10); got != aboveMax {
		t.Errorf("SkipHoles(1, 1<<32+10) = %d, want %d", got, aboveMax)
	}
}

func TestDefineMatchResultPropertiesRoomCheck(t *testing.T) {
	r := heap.NewTestArrayRealm()

	assertPanics := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic, got none", name)
			}
		}()
		fn()
	}

	assertPanics("DefineMatchResultProperties with room=2", func() {
		a := r.NewArrayWithRoom(1, 2)
		r.DefineMatchResultProperties(a, heap.Number(0), heap.Undefined, heap.Undefined)
	})
	assertPanics("DefineMatchResultPropertiesWithIndices with room=3", func() {
		a := r.NewArrayWithRoom(1, 3)
		r.DefineMatchResultPropertiesWithIndices(a, heap.Number(0), heap.Undefined, heap.Undefined, heap.Undefined)
	})

	a3 := r.NewArrayWithRoom(1, 3)
	r.DefineMatchResultProperties(a3, heap.Number(0), heap.Undefined, heap.Undefined)
	if got := heap.ObjectSlotCount(a3); got != 3 {
		t.Errorf("DefineMatchResultProperties SlotCount = %d, want 3", got)
	}

	a4 := r.NewArrayWithRoom(1, 4)
	r.DefineMatchResultPropertiesWithIndices(a4, heap.Number(0), heap.Undefined, heap.Undefined, heap.Undefined)
	if got := heap.ObjectSlotCount(a4); got != 4 {
		t.Errorf("DefineMatchResultPropertiesWithIndices SlotCount = %d, want 4", got)
	}
}

func TestWeakTableClearsEmptyPrims(t *testing.T) {
	first, table := heap.NewWeakTable(), heap.NewWeakTable()
	kept := heap.ObjectValue(heap.NewObject(nil))
	first.Set(kept, heap.Number(0))
	table.Set(kept, heap.Number(1))
	// Grow weakPrims slots above minShrinkWeakPrimSlots (64) with temporary keys, let them be
	// collected, and trigger a non-shrinking rebuild (same GC epoch / recent insert) so slots
	// stay > 64 with only kept alive; deleting kept then empties weakPrims and clears t.prims.
	func() {
		temp := make([]heap.Value, 120)
		for i := range temp {
			temp[i] = heap.ObjectValue(heap.NewObject(nil))
			first.Set(temp[i], heap.Number(0))
			table.Set(temp[i], heap.Number(float64(i+2)))
		}
	}()
	for range 5 {
		runtime.GC()
		// Insert and delete a key to trigger rebuild while len(slots) > 64.
		k := heap.ObjectValue(heap.NewObject(nil))
		first.Set(k, heap.Number(0))
		table.Set(k, heap.Number(99))
		table.Delete(k)
	}
	if !table.Delete(kept) {
		t.Error("expected Delete(kept) to report true")
	}
	if _, ok := table.Get(kept); ok {
		t.Error("Get after emptying returned ok=true")
	}
	if table.Delete(kept) {
		t.Error("Delete after emptying returned true")
	}
	// Re-insert must work cleanly even after weakPrims was cleared.
	table.Set(kept, heap.Number(42))
	if v, ok := table.Get(kept); !ok || v.Number() != 42 {
		t.Errorf("Get(kept) after re-insert = (%v, %v), want (42, true)", v.Number(), ok)
	}
	runtime.KeepAlive(first)
}

func TestCurrentGCEpochAdvancesUnderConcurrentLoad(t *testing.T) {
	start := heap.CurrentGCEpoch()
	var stop atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				_ = heap.CurrentGCEpoch()
				runtime.Gosched()
			}
		})
	}
	advanced := false
	for range 20 {
		runtime.GC()
		if heap.CurrentGCEpoch() != start {
			advanced = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	stop.Store(true)
	wg.Wait()
	if !advanced {
		t.Errorf("CurrentGCEpoch stayed frozen at %d under concurrent polling", start)
	}
}

func TestLargeStringTableCountSweepWithHighAddedBytes(t *testing.T) {
	r := heap.NewTestArrayRealm()
	pad := strings.Repeat("x", 100*1024)
	for i := range 200 {
		_ = r.Intern(wtf8.String(strconv.Itoa(i) + pad))
	}
	runtime.GC()
	// Insert more large strings; count-based sweep must still run even after addedBytes >= 4 MiB.
	for i := 200; i < 300; i++ {
		_ = r.Intern(wtf8.String(strconv.Itoa(i) + pad))
	}
	if got := heap.LargeInternedCountForTest(r); got > 150 {
		t.Errorf("LargeInternedCountForTest = %d, want <= 150 after count-based sweep", got)
	}
}

func TestSparseIndexCacheReleasedOnInvalidationAndSweepStale(t *testing.T) {
	t.Run("Invalidation", func(t *testing.T) {
		r := heap.NewTestArrayRealm()
		o := heap.NewObject(heap.RealmObjectShape(r))
		heap.ObjectMakePrivate(o)
		const n = 4200
		keys := make([]*heap.Object, n)
		for i := range n {
			k := r.Intern(wtf8.String(strconv.Itoa(i + 100000)))
			keys[i] = k
			heap.SpaceAdd(r.Space, o, k, heap.Number(float64(i)), heap.FlagsData)
		}
		if got := len(heap.PopulateSparseIndexCacheForTest(o)); got != n {
			t.Fatalf("PopulateSparseIndexCacheForTest len = %d, want %d", got, n)
		}
		if heap.SparseIndexCacheCapForTest(r.Space) <= 4096 {
			t.Fatalf("expected sparse index cache cap > 4096, got %d", heap.SparseIndexCacheCapForTest(r.Space))
		}
		for i := range 20 {
			heap.SpaceDeletePlainNamed(r.Space, o, keys[i])
		}
		if got := heap.SparseIndexCacheCapForTest(r.Space); got != 0 {
			t.Errorf("SparseIndexCacheCapForTest after >16 removals = %d, want 0", got)
		}
	})

	t.Run("SweepStaleOnCollectedShape", func(t *testing.T) {
		r := heap.NewTestArrayRealm()
		func() {
			o := heap.NewObject(heap.RealmObjectShape(r))
			heap.ObjectMakePrivate(o)
			const n = 4200
			for i := range n {
				k := r.Intern(wtf8.String(strconv.Itoa(i + 200000)))
				heap.SpaceAdd(r.Space, o, k, heap.Number(float64(i)), heap.FlagsData)
			}
			_ = heap.PopulateSparseIndexCacheForTest(o)
		}()
		for range 5 {
			runtime.GC()
			heap.SpaceSweepStale(r.Space)
			if heap.SparseIndexCacheCapForTest(r.Space) == 0 {
				break
			}
		}
		if got := heap.SparseIndexCacheCapForTest(r.Space); got != 0 {
			t.Errorf("SparseIndexCacheCapForTest after GC + SweepStale = %d, want 0", got)
		}
	})
}

func TestCopyStringPreservesSliceBackingLen(t *testing.T) {
	realmA, realmB := heap.NewTestTwoRealms()
	big := realmA.NewString(wtf8.String(strings.Repeat("a", 8192)))
	// Substring of 4000 bytes (> 8192/4) creates a sliceText with backingLen=8192.
	mid := realmA.Substring(big, 0, 4000)
	if !heap.SharesStringBacking(big, mid) {
		t.Fatal("expected mid to share backing with big")
	}
	copied := realmB.CopyString(mid)
	// Taking a 1000-byte substring (<= 8192/4) in realmB must detach because backingLen=8192 was preserved.
	small := realmB.Substring(copied, 0, 1000)
	if heap.SharesStringBacking(big, small) {
		t.Error("small substring after CopyString still shares 8192-byte backing buffer")
	}
}

func TestLegacyRegExpStaticsCopyForeignString(t *testing.T) {
	realmA, realmB := heap.NewTestTwoRealms()
	foreign := realmA.NewString(wtf8.String(strings.Repeat("z", 100)))
	heap.RealmSetLegacyRegExpInput(realmB, foreign)
	if got := heap.ShapeRealm(heap.ValueRawObject(heap.RealmLegacyRegExpInput(realmB))); got != nil {
		t.Errorf("LegacyRegExpInput realm = %p, want nil", got)
	}
	heap.RealmUpdateLegacyRegExpStaticProperties2(realmB, foreign, 0, 10)
	str, _ := heap.RealmLegacyRegExpMatch(realmB)
	if got := heap.ShapeRealm(heap.ValueRawObject(str)); got != nil {
		t.Errorf("LegacyRegExpMatch subject realm = %p, want nil", got)
	}
}

func TestBuilderBackingLenDetach(t *testing.T) {
	r, _ := heap.NewTestTwoRealms()
	var sb strings.Builder
	sb.Grow(16384)
	sb.WriteString(strings.Repeat("a", 4100))
	built := r.NewStringBuilder(&sb, true)
	sub := r.Substring(built, 0, 1024)
	if heap.SharesStringBacking(built, sub) {
		t.Error("1024-byte substring of 4100-byte string built in 16384-byte builder still shares backing array")
	}
}

func TestElemsDataGCLivenessAndRelease(t *testing.T) {
	r := heap.NewTestArrayRealm()
	arr := r.NewArray(nil)
	var w0, w1 weak.Pointer[heap.Object]
	func() {
		o0 := heap.NewObject(heap.RealmObjectShape(r))
		o1 := heap.NewObject(heap.RealmObjectShape(r))
		w0 = weak.Make(o0)
		w1 = weak.Make(o1)
		heap.ObjectPushElement(arr, heap.ObjectValue(o0))
		heap.ObjectPushElement(arr, heap.ObjectValue(o1))
	}()
	for range 3 {
		runtime.GC()
	}
	if w0.Value() == nil || w1.Value() == nil {
		t.Fatalf("boxed array elements were prematurely collected: w0=%v w1=%v", w0.Value(), w1.Value())
	}
	heap.PollerTruncateElements(&r.Space.Poller, arr, 1)
	collected := false
	for range 10 {
		runtime.GC()
		if w1.Value() == nil {
			collected = true
			break
		}
	}
	if !collected {
		t.Error("truncated boxed array element was not collected")
	}
	if w0.Value() == nil {
		t.Error("retained boxed array element was collected")
	}
	runtime.KeepAlive(arr)
}
