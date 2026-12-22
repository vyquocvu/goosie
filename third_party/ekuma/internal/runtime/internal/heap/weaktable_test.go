// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func newKeys(n int) []heap.Value {
	keys := make([]heap.Value, n)
	for i := range keys {
		keys[i] = heap.ObjectValue(heap.NewObject(nil))
	}
	return keys
}

// useLightly deletes and sets the entries of keys in t a few times in each of several cycles of
// garbage collection, and stops early once done reports true. It returns the values it set last.
func useLightly(t *heap.WeakTable, keys []heap.Value, value func(i int) heap.Value, done func() bool) []heap.Value {
	last := make([]heap.Value, len(keys))
	for i, k := range keys {
		last[i], _ = t.Get(k)
	}
	for range 10 {
		runtime.GC()
		if done() {
			break
		}
		for i := range 128 {
			j := i % len(keys)
			t.Delete(keys[j])
			last[j] = value(i)
			t.Set(keys[j], last[j])
		}
	}
	return last
}

// TestWeakTableReleasesPrimitiveEntries tests that a table gives up the storage of its secondary
// primitive entries once most of them were deleted or their keys collected, and the table has
// been used only lightly for a while.
func TestWeakTableReleasesPrimitiveEntries(t *testing.T) {
	for _, collect := range []bool{false, true} {
		name := "deleted"
		if collect {
			name = "collected"
		}
		t.Run(name, func(t *testing.T) {
			const n, kept = 4000, 8
			// first holds the first entry of each key, so that the entries of table are secondary.
			first, table := heap.NewWeakTable(), heap.NewWeakTable()
			keys := newKeys(n)
			for i, k := range keys {
				first.Set(k, heap.Number(0))
				table.Set(k, heap.Number(float64(i)))
			}
			slots, block := heap.WeakPrimStorage(table)
			if collect {
				clear(keys[2*kept:])
			} else {
				for _, k := range keys[2*kept:] {
					table.Delete(k)
				}
			}
			steady, toggled := keys[:kept], keys[kept:2*kept]

			last := useLightly(table, toggled, func(i int) heap.Value {
				return heap.Number(float64(i))
			}, func() bool {
				return slots.Value() == nil && block.Value() == nil
			})
			if slots.Value() != nil {
				t.Error("the old slots are still reachable")
			}
			if block.Value() != nil {
				t.Error("the last old block is still reachable")
			}
			for i, k := range steady {
				if v, ok := table.Get(k); !ok || v.Number() != float64(i) {
					t.Errorf("steady entry %d: got %v, %t, want %d, true", i, v.Number(), ok, i)
				}
			}
			for i, k := range toggled {
				if v, ok := table.Get(k); !ok || !heap.SameValue(nil, v, last[i]) {
					t.Errorf("toggled entry %d: got %v, %t, want %v, true", i, v.Number(), ok, last[i].Number())
				}
			}
			runtime.KeepAlive(first)
		})
	}
}

// TestWeakTableShrinkKeepsValueCleanup tests that a table that gave up the storage for its
// deleted heap values still releases the remaining values once it is collected.
func TestWeakTableShrinkKeepsValueCleanup(t *testing.T) {
	const n, kept = 4000, 8
	table := heap.NewWeakTable()
	keys := newKeys(n)
	for _, k := range keys {
		table.Set(k, heap.ObjectValue(heap.NewObject(nil)))
	}
	for _, k := range keys[2*kept:] {
		table.Delete(k)
	}
	keys = keys[:2*kept]
	useLightly(table, keys[kept:], func(int) heap.Value {
		return heap.ObjectValue(heap.NewObject(nil))
	}, func() bool {
		return false
	})

	values := make([]weak.Pointer[heap.Object], len(keys))
	for i, k := range keys {
		v, _ := table.Get(k)
		values[i] = weak.Make(heap.ValueRawObject(v))
	}
	table = nil
	released := func() bool {
		for _, v := range values {
			if v.Value() != nil {
				return false
			}
		}
		return true
	}
	// The values are released by a cleanup after the table is collected.
	for i := 0; i < 20 && !released(); i++ {
		runtime.GC()
	}
	if !released() {
		t.Error("the values of a collected table are still reachable")
	}
	runtime.KeepAlive(keys)
}

// TestStringTableSkipsSameEpochByteSweep verifies that interning many megabytes of large strings
// without a GC cycle does not repeatedly sweep the table on every byte budget threshold.
func TestStringTableSkipsSameEpochByteSweep(t *testing.T) {
	r := heap.NewTestArrayRealm()

	oldGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(oldGC)
	runtime.GC()
	// Align the string table epoch with the current GC epoch after disabling GC.
	heap.SyncStringTableEpochForTest(r)

	probe := wtf8.String("probe_short_interned_key")
	probeObj := r.Intern(probe)
	if !heap.InternedIsStrongForTest(r, probe) {
		t.Fatal("freshly interned short string should start strong")
	}

	// Intern > 2x internedBytesMinSweep (4 MiB) of large strings in the same GC epoch.
	pad := strings.Repeat("x", 512*1024)
	kept := make([]*heap.Object, 20)
	for i := range kept {
		s := wtf8.String(fmt.Sprintf("%04d%s", i, pad))
		kept[i] = r.Intern(s)
	}
	if !heap.InternedIsStrongForTest(r, probe) {
		t.Error("string table swept redundantly in the same GC epoch")
	}
	runtime.KeepAlive(probeObj)
	runtime.KeepAlive(kept)
}

// TestSweptTableEpochPeriodicSweep verifies that a large sweptTable sweeps after 256 inserts
// once a GC cycle has completed, without sweeping redundantly within the same GC epoch.
func TestSweptTableEpochPeriodicSweep(t *testing.T) {
	const base = 4096
	var tbl heap.SweptTableForTest
	vals := make([]int, base+1000)
	for i := range base {
		vals[i] = i
		tbl.Put(i, &vals[i], 1024, false)
	}
	oldGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(oldGC)
	gcAndAdvanceEpoch := func() {
		start := heap.CurrentGCEpoch()
		for range 10 {
			runtime.GC()
			runtime.Gosched()
			if heap.CurrentGCEpoch() != start {
				return
			}
		}
	}
	gcAndAdvanceEpoch()
	// Sweep once so inserts is 0 and sweepAt is 1.5*base (6144).
	tbl.Sweep()
	// Insert a strong probe entry and 512 more entries in the same GC epoch (no GC).

	probeKey := base
	vals[probeKey] = probeKey
	tbl.Put(probeKey, &vals[probeKey], 1024, false)
	if !tbl.IsStrong(probeKey) {
		t.Fatal("probe entry should start strong")
	}
	for i := 1; i <= 512; i++ {
		k := base + i
		vals[k] = k
		tbl.Put(k, &vals[k], 1024, false)
	}
	if !tbl.IsStrong(probeKey) {
		t.Error("sweptTable swept redundantly within the same GC epoch")
	}
	// After a GC cycle completes, 256 inserts must trigger the epoch sweep regardless of len(entries).
	gcAndAdvanceEpoch()
	for i := 513; i <= 768; i++ {
		k := base + i
		vals[k] = k
		tbl.Put(k, &vals[k], 1024, false)
	}
	if tbl.IsStrong(probeKey) {
		t.Error("sweptTable did not sweep after 256 inserts in a new GC epoch")
	}
	runtime.KeepAlive(vals)
}

// TestLargeInternedKeyReleasesBackingBytesWhenIdle verifies that a large interned string
// releases its cloned backing bytes once unreachable without further insertions, while kept
// large strings remain reachable and lookup without insertion does not populate the table.
func TestLargeInternedKeyReleasesBackingBytesWhenIdle(t *testing.T) {
	r := heap.NewTestArrayRealm()

	// Kept large string stays alive across GC.
	heap.SpaceStartBuiltins(r.Space)
	keptText := wtf8.String("kept_" + strings.Repeat("K", 4096))
	keptObj := r.Intern(keptText)
	heap.SpaceFinishBuiltins(r.Space)
	keptWeak := weak.Make(keptObj)
	keptObj = nil

	var wObj weak.Pointer[heap.Object]
	var wBacking weak.Pointer[byte]
	func() {
		dyn := wtf8.String("idle_" + strings.Repeat("Z", 4096))
		o := r.Intern(dyn)
		wObj = weak.Make(o)
		wBacking = heap.WeakStringBackingForTest(o)
	}()

	for range 20 {
		runtime.GC()
		if wObj.Value() == nil && wBacking.Value() == nil {
			break
		}
	}
	if wObj.Value() != nil {
		t.Error("large interned string object was not collected while idle")
	}
	if wBacking.Value() != nil {
		t.Error("large interned string backing bytes were not released while idle")
	}
	if keptWeak.Value() == nil {
		t.Error("kept large interned string was collected")
	}
	if got := heap.LookupInternedForTest(r, keptText); got != keptWeak.Value() {
		t.Error("lookup did not return the kept large string")
	}

	probe := wtf8.String("idle_" + strings.Repeat("Z", 4096))
	if got := heap.LookupInternedForTest(r, probe); got != nil {
		t.Error("lookup of collected large string returned non-nil")
	}
	// Lookup without insertion must not add an entry.
	missing := wtf8.String("missing_" + strings.Repeat("M", 4096))
	if got := heap.LookupInternedForTest(r, missing); got != nil {
		t.Error("lookup of absent large string returned non-nil")
	}
	reinterned := r.Intern(probe)
	if got := r.Intern(wtf8.String("idle_" + strings.Repeat("Z", 4096))); got != reinterned {
		t.Error("re-interned large string did not preserve canonical identity")
	}
	runtime.KeepAlive(reinterned)
	runtime.KeepAlive(r)
}

// TestLargeStringTableCollisionsAndReplacement verifies full WTF-8 content checks on hash
// collisions, replacement of dead entries in place, and bucket cleanup on sweep.
func TestLargeStringTableCollisionsAndReplacement(t *testing.T) {
	r := heap.NewTestArrayRealm()
	var tbl heap.LargeStringTableForTest
	const h = 0x123456789abcdef0

	// Two distinct WTF-8 strings (including lone-surrogate bytes \xed\xa0\x80 vs \xed\xa0\x81) under one hash.
	s1 := wtf8.String(strings.Repeat("a", 2048) + "\xed\xa0\x80")
	s2 := wtf8.String(strings.Repeat("a", 2048) + "\xed\xa0\x81")
	s3 := wtf8.String(strings.Repeat("a", 2048) + "\xed\xa0\x82")

	o2 := heap.NewLargeInternedObjectForTest(r, s2, false)
	var w1 weak.Pointer[heap.Object]
	var w1Backing weak.Pointer[byte]
	func() {
		o1 := heap.NewLargeInternedObjectForTest(r, s1, false)
		w1 = weak.Make(o1)
		w1Backing = heap.WeakStringBackingForTest(o1)
		tbl.AddHash(h, o1)
		tbl.AddHash(h, o2)

		if got := tbl.LookupHash(h, s1); got != o1 {
			t.Error("LookupHash(s1) did not return o1 on hash collision")
		}
		if got := tbl.LookupHash(h, s2); got != o2 {
			t.Error("LookupHash(s2) did not return o2 on hash collision")
		}
		if got := tbl.LookupHash(h, s3); got != nil {
			t.Error("LookupHash(s3) returned non-nil for absent colliding string")
		}
		if got := tbl.Count(); got != 2 {
			t.Errorf("Count() = %d, want 2", got)
		}
	}()

	for range 20 {
		runtime.GC()
		if w1.Value() == nil && w1Backing.Value() == nil {
			break
		}
	}
	if w1.Value() != nil || w1Backing.Value() != nil {
		t.Fatal("colliding dead entry did not release object and backing bytes")
	}
	if got := tbl.LookupHash(h, s1); got != nil {
		t.Error("LookupHash(s1) returned non-nil after o1 died")
	}
	if got := tbl.LookupHash(h, s2); got != o2 {
		t.Error("LookupHash(s2) lost live sibling after o1 died")
	}

	// Re-inserting s1 reuses the dead slot in place without growing count.
	o1b := heap.NewLargeInternedObjectForTest(r, s1, false)
	tbl.AddHash(h, o1b)
	if got := tbl.Count(); got != 2 {
		t.Errorf("Count() after in-place replacement = %d, want 2", got)
	}
	if got := tbl.LookupHash(h, s1); got != o1b {
		t.Error("LookupHash(s1) did not return replacement o1b")
	}
	if got := tbl.LookupHash(h, s2); got != o2 {
		t.Error("LookupHash(s2) did not return o2 after replacement")
	}

	// Dropping o1b and sweeping promotes o2 to only and shrinks count to 1.
	w1b := weak.Make(o1b)
	o1b = nil
	for range 20 {
		runtime.GC()
		if w1b.Value() == nil {
			break
		}
	}
	tbl.Sweep()
	if got := tbl.Count(); got != 1 {
		t.Errorf("Count() after sweeping o1b = %d, want 1", got)
	}
	if got := tbl.LookupHash(h, s2); got != o2 {
		t.Error("LookupHash(s2) failed after sweep promoted o2")
	}

	// Dropping o2 and sweeping deletes the empty bucket.
	w2 := weak.Make(o2)
	o2 = nil
	for range 20 {
		runtime.GC()
		if w2.Value() == nil {
			break
		}
	}
	tbl.Sweep()
	if got := tbl.Count(); got != 0 {
		t.Errorf("Count() after sweeping all entries = %d, want 0", got)
	}
	if got := tbl.BucketCount(); got != 0 {
		t.Errorf("BucketCount() after sweeping all entries = %d, want 0", got)
	}
}

func TestInternPromotesWeakToKept(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    wtf8.String
	}{
		{
			name: "Regular",
			s:    wtf8.String("DurationFormat"),
		},
		{
			name: "Large",
			s:    wtf8.String("LazyBuiltinKey_" + strings.Repeat("K", 2048)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := heap.NewTestArrayRealm()
			// Intern dynamically before StartBuiltins, then sweep so the entry is weak.
			orig := r.Intern(tc.s)
			heap.SyncStringTableEpochForTest(r)
			if heap.IsKeptForTest(orig) {
				t.Fatal("dynamic string unexpectedly marked kept before StartBuiltins")
			}
			if heap.InternedIsStrongForTest(r, tc.s) {
				t.Fatal("dynamic string unexpectedly strong after sweep")
			}

			// Re-intern during lazy built-in initialization under keepNew.
			if !heap.SpaceStartBuiltins(r.Space) {
				t.Fatal("StartBuiltins returned false")
			}
			promoted := r.Intern(tc.s)
			heap.SpaceFinishBuiltins(r.Space)

			if promoted != orig {
				t.Error("Intern during StartBuiltins did not return existing interned object")
			}
			if !heap.IsKeptForTest(promoted) {
				t.Error("promoted string missing objKept")
			}
			if !heap.InternedIsStrongForTest(r, tc.s) {
				t.Error("promoted string not stored as strong reference")
			}

			// Drop local references, sweep and GC; the string must stay alive with identical pointer.
			origWeak := weak.Make(orig)
			orig = nil
			promoted = nil
			heap.SyncStringTableEpochForTest(r)
			for range 10 {
				runtime.GC()
			}
			heap.SyncStringTableEpochForTest(r)
			for range 10 {
				runtime.GC()
			}
			if origWeak.Value() == nil {
				t.Fatal("promoted kept string was collected after GC and sweep")
			}
			if got := r.Intern(tc.s); got != origWeak.Value() {
				t.Error("re-interning promoted string returned different object pointer")
			}
			runtime.KeepAlive(r)
		})
	}
}

func TestDeleteElementAdversarialOrderSparsifies(t *testing.T) {
	r := heap.NewTestArrayRealm()
	const n = 500000
	vals := make([]heap.Value, n)
	for i := range vals {
		vals[i] = heap.Number(float64(i))
	}
	arr := r.NewArray(vals)
	weakBacking := heap.WeakElemsBackingForTest(arr)
	if weakBacking.Value() == nil {
		t.Fatal("expected dense elems backing slice")
	}

	// Adversarial order: delete all even indices first, then odd indices until sparsified.
	for i := uint32(0); i < n; i += 2 {
		if elemsLen, _ := heap.ElemsLenAndSparseForTest(arr); int(i) < elemsLen {
			if !heap.RealmDeleteElement(r, arr, i) {
				t.Fatalf("DeleteElement(%d) failed", i)
			}
		} else {
			break
		}
	}
	for i := uint32(1); i < n; i += 2 {
		if elemsLen, _ := heap.ElemsLenAndSparseForTest(arr); int(i) < elemsLen {
			if !heap.RealmDeleteElement(r, arr, i) {
				t.Fatalf("DeleteElement(%d) failed", i)
			}
		} else {
			break
		}
	}

	elemsLen, sparse := heap.ElemsLenAndSparseForTest(arr)
	if elemsLen != 0 || !sparse {
		t.Errorf("after deleting all elements: elemsLen=%d sparse=%v, want 0, true", elemsLen, sparse)
	}
	for range 20 {
		runtime.GC()
		if weakBacking.Value() == nil {
			break
		}
	}
	if weakBacking.Value() != nil {
		t.Error("backing dense elems slice was not released after adversarial-order deletion")
	}
	runtime.KeepAlive(arr)
}

func TestSparseIndexCacheShrinksIndices(t *testing.T) {
	r := heap.NewTestArrayRealm()
	big := r.NewArray(nil)
	for i := range uint32(6000) {
		heap.RealmAddIndex(r, big, 1000000+i*100, heap.Number(float64(i)), heap.FlagsData)
	}
	if n := heap.ListSparseIndicesForTest(r, big); n != 6000 {
		t.Fatalf("big sparse indices = %d, want 6000", n)
	}
	if capBefore := heap.SparseIndicesCapForTest(r); capBefore < 6000 {
		t.Fatalf("cap before shrink = %d, want >= 6000", capBefore)
	}

	small := r.NewArray(nil)
	heap.RealmAddIndex(r, small, 1000000, heap.Number(1), heap.FlagsData)
	if n := heap.ListSparseIndicesForTest(r, small); n != 1 {
		t.Fatalf("small sparse indices = %d, want 1", n)
	}
	if capAfter := heap.SparseIndicesCapForTest(r); capAfter > 4096 {
		t.Errorf("sparseIndexCache.indices cap after small array = %d, want <= 4096", capAfter)
	}
}

func TestLargeKeyLookupPolls(t *testing.T) {
	r := heap.NewTestArrayRealm()
	heap.SpaceInitPrimitiveShapes(r.Space)
	key := wtf8.String(strings.Repeat("k", poll.Chunk+1))
	interned := heap.RealmInternString(r, nil, key)
	var polls int
	if got := heap.RealmInternString(r, poll.Func(func() { polls++ }), key); got != interned {
		t.Error("InternString lost the interned key")
	}
	if polls < 2 {
		t.Errorf("InternString polled %d times, want polls during hashing and comparison", polls)
	}

	sym := r.RegisteredSymbol(key)
	heap.PollerStartPollWatchdog(&r.Space.Poller, 0, nil)
	if got := r.RegisteredSymbol(key); got != sym {
		t.Error("RegisteredSymbol returned a different symbol")
	}
	if n, _ := heap.PollerStopPollWatchdog(&r.Space.Poller); n < 2 {
		t.Errorf("RegisteredSymbol polled %d times, want polls during hashing and comparison", n)
	}
	heap.PollerStartPollWatchdog(&r.Space.Poller, 0, nil)
	if got, ok := r.KeyForSymbol(sym); !ok || got != key {
		t.Error("KeyForSymbol lost the large key")
	}
	if n, _ := heap.PollerStopPollWatchdog(&r.Space.Poller); n < 2 {
		t.Errorf("KeyForSymbol polled %d times, want polls during hashing and comparison", n)
	}
}

func TestSymbolRegistryReclaimsUnreachableSymbols(t *testing.T) {
	r := heap.NewTestArrayRealm()
	heap.SpaceInitPrimitiveShapes(r.Space)

	// Keep one registered symbol alive across GC cycles and verify KeyForSymbol / CanBeHeldWeakly.
	liveKey := wtf8.String("live_registered_symbol")
	liveSym := r.RegisteredSymbol(liveKey)

	const count = 50
	weakSyms := make([]weak.Pointer[heap.Object], count)
	weakBytes := make([]weak.Pointer[byte], count)
	pad := strings.Repeat("s", 1<<20)
	func() {
		for i := range count {
			key := wtf8.String(fmt.Sprintf("%04d_%s", i, pad))
			sym := r.RegisteredSymbol(key)
			weakSyms[i] = weak.Make(sym)
			weakBytes[i] = heap.WeakStringBackingForTest(sym)
		}
	}()

	var aliveSyms, aliveBytes int
	for range 20 {
		runtime.GC()
		aliveSyms, aliveBytes = 0, 0
		for i := range count {
			if weakSyms[i].Value() != nil {
				aliveSyms++
			}
			if weakBytes[i].Value() != nil {
				aliveBytes++
			}
		}
		if aliveSyms == 0 && aliveBytes == 0 {
			break
		}
	}
	heap.SpaceSweepStale(r.Space)
	if got := heap.SymbolRegistryCountForTest(r); got != 1 {
		t.Errorf("symbolRegistry entry count = %d, want 1 (only live symbol)", got)
	}
	if aliveSyms != 0 || aliveBytes != 0 {
		t.Errorf("unreachable registered symbols retained: syms=%d bytes=%d, want 0, 0", aliveSyms, aliveBytes)
	}

	// Live registered symbol must still be recognized by KeyForSymbol and rejected by CanBeHeldWeakly.
	if k, ok := r.KeyForSymbol(liveSym); !ok || k != liveKey {
		t.Errorf("KeyForSymbol(liveSym) = (%q, %v), want (%q, true)", k, ok, liveKey)
	}
	if r.CanBeHeldWeakly(heap.ObjectValue(liveSym)) {
		t.Error("CanBeHeldWeakly(liveSym) = true, want false for registered symbol")
	}
	if got := r.RegisteredSymbol(liveKey); got != liveSym {
		t.Error("RegisteredSymbol(liveKey) returned a different symbol while liveSym is alive")
	}
	runtime.KeepAlive(liveSym)
}

func TestWeakTableDeleteShrinksTables(t *testing.T) {
	r := heap.NewTestArrayRealm()
	heap.SpaceInitPrimitiveShapes(r.Space)

	t.Run("objectKeys", func(t *testing.T) {
		const n = 512
		first, table := heap.NewWeakTable(), heap.NewWeakTable()
		keys := newKeys(n)
		for _, k := range keys {
			first.Set(k, heap.Number(0))
			table.Set(k, heap.ObjectValue(heap.NewObject(nil)))
		}
		if room := heap.WeakTableKeysRoomForTest(table); room < n {
			t.Fatalf("room before deletes = %d, want >= %d", room, n)
		}
		for _, k := range keys {
			if !table.Delete(k) {
				t.Fatal("Delete returned false")
			}
		}
		if room := heap.WeakTableKeysRoomForTest(table); room > 64 {
			t.Errorf("weakTableKeys.room after bulk delete = %d, want <= 64", room)
		}
		runtime.KeepAlive(first)
		runtime.KeepAlive(keys)
	})

	t.Run("symbolKeysPrimValues", func(t *testing.T) {
		const n = 512
		first, table := heap.NewWeakTable(), heap.NewWeakTable()
		syms := make([]heap.Value, n)
		for i := range syms {
			syms[i] = heap.ObjectValue(r.NewSymbol(wtf8.String(fmt.Sprintf("sym%d", i)), true))
			first.Set(syms[i], heap.Number(0))
			table.Set(syms[i], heap.Number(float64(i)))
		}
		if slots := heap.WeakTablePrimSlotsLenForTest(table); slots <= 64 {
			t.Fatalf("prim slots before deletes = %d, want > 64", slots)
		}
		for _, k := range syms {
			if !table.Delete(k) {
				t.Fatal("Delete returned false")
			}
		}
		if slots := heap.WeakTablePrimSlotsLenForTest(table); slots > 64 {
			t.Errorf("weakPrims slots after deleting all symbol keys = %d, want <= 64", slots)
		}
		runtime.KeepAlive(first)
		runtime.KeepAlive(syms)
	})
}

func TestInternedShortKeysShrinkAfterGCAndSweepStale(t *testing.T) {
	r := heap.NewTestArrayRealm()
	heap.SpaceInitPrimitiveShapes(r.Space)
	const n = 50000
	func() {
		held := make([]*heap.Object, n)
		for i := range n {
			held[i] = r.Intern(wtf8.String(fmt.Sprintf("k%d", i)))
		}
		if got := heap.InternedCountForTest(r); got < n {
			t.Fatalf("interned count before GC = %d, want >= %d", got, n)
		}
		runtime.KeepAlive(held)
	}()
	for range 6 {
		runtime.GC()
		// A sweep can leave too few keys to check the GC epoch on every call.
		for range heap.IdleSweepInterval {
			heap.SpaceSweepStale(r.Space)
		}
		if heap.InternedCountForTest(r) == 0 {
			break
		}
	}
	if got := heap.InternedCountForTest(r); got != 0 {
		t.Errorf("interned count after GC + SweepStale = %d, want 0", got)
	}
}

func TestSweptTablePutAfterFullSweep(t *testing.T) {
	const minSweep = 4
	var tbl heap.SweptTableForTest
	func() {
		// Allocate a slice larger than the tiny-allocator threshold so GC reliably collects it.
		vals := make([]int, 16)
		for i := range minSweep {
			vals[i] = i
			tbl.Put(i, &vals[i], minSweep, true)
		}
	}()
	for range 20 {
		runtime.GC()
		allDead := true
		for i := range minSweep {
			if tbl.Get(i) != nil {
				allDead = false
				break
			}
		}
		if allDead {
			break
		}
	}
	for i := range minSweep {
		if tbl.Get(i) != nil {
			t.Fatalf("entry %d was not collected before Put", i)
		}
	}
	live := 42
	tbl.Put(minSweep, &live, minSweep, true)
	if got := tbl.Get(minSweep); got != &live {
		t.Errorf("Get(%d) = %v, want %v", minSweep, got, &live)
	}
	runtime.KeepAlive(&live)
}
