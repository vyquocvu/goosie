// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collection_test

import (
	"math"
	"math/big"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/collection"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// rest returns the keys from the cursor c on as numbers.
func rest(t *collection.Table, c *collection.Cursor) []float64 {
	var out []float64
	for {
		k, _, ok := t.Next(nil, c)
		if !ok {
			return out
		}
		out = append(out, k.Number())
	}
}

func seq(from, to int) []float64 {
	var out []float64
	for i := from; i < to; i++ {
		out = append(out, float64(i))
	}
	return out
}

func TestCursorAcrossCompaction(t *testing.T) {
	var tab collection.Table
	for i := range 100 {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}
	c := tab.Start()
	if got := rest(&tab, &c); len(got) != 100 {
		t.Fatalf("got %d keys, want 100", len(got))
	}
	c = tab.Start()
	for range 10 {
		tab.Next(nil, &c)
	}
	// Deleting most entries compacts the table several times, and a deleted key that is
	// added again moves to the end.
	for i := range 80 {
		tab.Delete(nil, heap.Number(float64(i)))
	}
	tab.Set(nil, heap.Number(5), heap.Undefined)
	want := append(seq(80, 100), 5)
	if got := rest(&tab, &c); !slices.Equal(got, want) {
		t.Errorf("after compaction: got %v, want %v", got, want)
	}
	if got := tab.Size(); got != 21 {
		t.Errorf("Size: got %d, want 21", got)
	}

	c = tab.Start()
	tab.Next(nil, &c)
	tab.Clear()
	tab.Set(nil, heap.Number(1), heap.Undefined)
	tab.Set(nil, heap.Number(2), heap.Undefined)
	if got, want := rest(&tab, &c), []float64{1, 2}; !slices.Equal(got, want) {
		t.Errorf("after Clear: got %v, want %v", got, want)
	}
}

func TestSameValueZero(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	// Below and above the size at which the table indexes its keys.
	for _, filler := range []int{0, 20} {
		var tab collection.Table
		for i := range filler {
			tab.Set(nil, heap.Number(float64(1000+i)), heap.Undefined)
		}
		tab.Set(nil, heap.Number(math.Copysign(0, -1)), heap.Number(1))
		tab.Set(nil, heap.Number(math.NaN()), heap.Number(2))
		tab.Set(nil, cx.NewString("key"), heap.Number(3))
		o := heap.ObjectValue(cx.NewObject(nil))
		tab.Set(nil, o, heap.Number(4))

		for _, tc := range []struct {
			key  heap.Value
			want float64
		}{
			{
				key:  heap.Number(0),
				want: 1,
			},
			{
				key:  heap.Number(math.Float64frombits(0x7ff8_0000_dead_beef)),
				want: 2,
			},
			{
				// The interned key has the same bytes as the packed key.
				key:  heap.ObjectValue(cx.Intern("key")),
				want: 3,
			},
			{
				key:  o,
				want: 4,
			},
		} {
			v, ok := tab.Get(nil, tc.key)
			if !ok || v.Number() != tc.want {
				t.Errorf("filler %d: Get(%s) = %v, %t; want %v", filler, cx.DisplayString(tc.key), cx.DisplayString(v), ok, tc.want)
			}
		}
		if tab.Has(nil, heap.ObjectValue(cx.NewObject(nil))) {
			t.Errorf("filler %d: another object is found", filler)
		}
		c := tab.Start()
		for {
			k, _, ok := tab.Next(nil, &c)
			if !ok {
				t.Errorf("filler %d: no zero key", filler)
				break
			}
			if k.IsNumber() && k.Number() == 0 {
				if math.Signbit(k.Number()) {
					t.Errorf("filler %d: the key -0 is not stored as +0", filler)
				}
				break
			}
		}
		// The trailing NUL changes the length but leaves the packed bits alone.
		tab.Set(nil, cx.NewString("key\x00"), heap.Number(5))
		if !tab.Delete(nil, heap.ObjectValue(cx.Intern("key"))) {
			t.Errorf("filler %d: Delete(key) returned false", filler)
		}
		if v, ok := tab.Get(nil, cx.NewString("key\x00")); !ok || v.Number() != 5 {
			t.Errorf("filler %d: Get(key with trailing NUL) after Delete = %v, %t; want 5, true", filler, v.Number(), ok)
		}
	}
}

func TestSameValueZeroBigInts(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	big64 := func() heap.Value {
		return heap.NewBigInt(nil, new(big.Int).Lsh(big.NewInt(1), 64))
	}
	// Below and above the size at which the table indexes its keys.
	for _, filler := range []int{0, 20} {
		var tab collection.Table
		for i := range filler {
			tab.Set(nil, heap.Number(float64(1000+i)), heap.Undefined)
		}
		// The bits of -1n are those of a NaN, and the bits of the smallest int64 are those of -0.
		tab.Set(nil, heap.BigIntFromInt64(-1), heap.Number(1))
		tab.Set(nil, heap.BigIntFromInt64(math.MinInt64), heap.Number(2))
		tab.Set(nil, big64(), heap.Number(3))
		tab.Set(nil, heap.NewBigInt(nil, new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 64))), heap.Number(4))
		// A key of many bits is stored and found quickly.
		huge := new(big.Int).Lsh(big.NewInt(3), 1<<26)
		tab.Set(nil, heap.NewBigInt(nil, huge), heap.Number(5))

		for _, tc := range []struct {
			key  heap.Value
			want float64
		}{
			{
				key:  heap.BigIntFromInt64(-1),
				want: 1,
			},
			{
				key:  heap.BigIntFromInt64(math.MinInt64),
				want: 2,
			},
			{
				// A BigInt with the same value that is another object.
				key:  big64(),
				want: 3,
			},
			{
				key:  heap.NewBigInt(nil, new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 64))),
				want: 4,
			},
			{
				key:  heap.NewBigInt(nil, new(big.Int).Set(huge)),
				want: 5,
			},
		} {
			v, ok := tab.Get(nil, tc.key)
			if !ok || v.Number() != tc.want {
				t.Errorf("filler %d: Get of %d bits = %v, %t; want %v", filler, tc.key.BigInt().BitLen(), cx.DisplayString(v), ok, tc.want)
			}
		}
		if tab.Has(nil, heap.BigIntFromInt64(0)) {
			t.Errorf("filler %d: 0n is found", filler)
		}
	}
}

// TestFindAfterDeletes tests that every live key is found while deleted entries are in the
// table, after the table grows, and in a clone.
func TestFindAfterDeletes(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	// A new string for every call, so that keys are found by their contents.
	key := func(i int) heap.Value {
		switch i % 4 {
		case 0:
			return heap.Number(float64(i))
		case 1:
			return cx.NewString(wtf8.String(strconv.Itoa(i)))
		case 2:
			return heap.BigIntFromInt64(-int64(i))
		default:
			return cx.NewString(wtf8.String("a key longer than sixteen bytes " + strconv.Itoa(i)))
		}
	}
	check := func(name string, tab *collection.Table, n int) {
		for i := range n {
			deleted := i < 300 && i%5 == 0
			if v, ok := tab.Get(nil, key(i)); ok == deleted || ok && v.Number() != float64(i) {
				t.Errorf("%s: Get(%d) = %s, %t", name, i, cx.DisplayString(v), ok)
			}
		}
	}
	var tab collection.Table
	for i := range 300 {
		tab.Set(nil, key(i), heap.Number(float64(i)))
	}
	// Too few deletions to compact the table.
	for i := 0; i < 300; i += 5 {
		tab.Delete(nil, key(i))
	}
	check("after deletes", &tab, 300)
	for i := 300; i < 1000; i++ {
		tab.Set(nil, key(i), heap.Number(float64(i)))
	}
	check("after growth", &tab, 1000)
	check("clone", tab.Clone(nil), 1000)
}

// TestGrowthByUnhashedKeys tests that number keys are found and missed when the storage of the
// entries grows only by keys that the slots do not locate.
func TestGrowthByUnhashedKeys(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var tab collection.Table
	var numbers int
	for i := range 1000 {
		if tab.Size() == collection.EntryStorage(&tab) {
			tab.Set(nil, cx.NewString(wtf8.String("a key longer than sixteen bytes "+strconv.Itoa(i))), heap.Undefined)
			continue
		}
		tab.Set(nil, heap.Number(float64(numbers)), heap.Undefined)
		numbers++
	}
	for i := range numbers + 1 {
		if got, want := tab.Has(nil, heap.Number(float64(i))), i < numbers; got != want {
			t.Errorf("Has(%d) = %t, want %t", i, got, want)
		}
	}
}

// TestStorageShrinks tests that deleting most entries gives up the storage that they used.
func TestStorageShrinks(t *testing.T) {
	var tab collection.Table
	for i := range 10000 {
		tab.Append(nil, heap.Number(float64(i)), heap.Undefined)
	}
	for i := range 9990 {
		tab.Delete(nil, heap.Number(float64(i)))
	}
	if got := collection.EntryStorage(&tab); got > 100 {
		t.Errorf("got storage for %d entries, want at most 100", got)
	}
	// The entries left are still found.
	if !tab.Has(nil, heap.Number(9995)) {
		t.Errorf("Has(9995) = false, want true")
	}
}

// TestReserveBeforeEntries tests that a table that reserves room before its first entries finds
// them.
func TestReserveBeforeEntries(t *testing.T) {
	var tab collection.Table
	tab.Reserve(nil, 1000)
	for i := range 10 {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}
	for i := range 11 {
		if got, want := tab.Has(nil, heap.Number(float64(i))), i < 10; got != want {
			t.Errorf("Has(%d) = %t, want %t", i, got, want)
		}
	}
}

// TestCopyFromPolls tests that copying many entries polls and copies every entry.
func TestCopyFromPolls(t *testing.T) {
	var src collection.Table
	n := 2 * poll.Interval
	for i := range n {
		src.Append(nil, heap.Number(float64(i)), heap.Undefined)
	}
	var polls int
	var dst collection.Table
	dst.CopyFrom(poll.Func(func() {
		polls++
	}), &src)
	if polls == 0 {
		t.Errorf("no polls while copying %d entries", n)
	}
	if got := dst.Size(); got != n {
		t.Errorf("Size: got %d, want %d", got, n)
	}
	if !dst.Has(nil, heap.Number(float64(n-1))) {
		t.Errorf("Has(%d) = false, want true", n-1)
	}
}

func TestCopyFromAfterDeletingAllEntries(t *testing.T) {
	var src, dst collection.Table
	src.Set(nil, heap.Number(1), heap.Number(42))
	dst.Set(nil, heap.Number(2), heap.Undefined)
	cursor := dst.Start()
	dst.Next(nil, &cursor)
	dst.Delete(nil, heap.Number(2))
	dst.CopyFrom(nil, &src)
	key, value, ok := dst.Next(nil, &cursor)
	if !ok || key.Number() != 1 || value.Number() != 42 {
		t.Errorf("next copied entry = (%v, %v, %t), want (1, 42, true)", key, value, ok)
	}
}

func TestReserveAfterDeletingAllEntries(t *testing.T) {
	var tab collection.Table
	for i := range 8 {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}
	for i := range 8 {
		tab.Delete(nil, heap.Number(float64(i)))
	}
	tab.Reserve(nil, 64)
	for i := range 64 {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}
	if got := tab.Size(); got != 64 {
		t.Errorf("size = %d, want 64", got)
	}
}

// TestShrinkGivesUpBlockPointers tests that a table that had room for many entries gives up the
// storage of its pointers to blocks, after Trim and after compacting, for one in proportion to its
// entries.
func TestShrinkGivesUpBlockPointers(t *testing.T) {
	const peak, left = 64 * 1024, 100
	for _, tt := range []struct {
		name   string
		fill   func(tab *collection.Table)
		shrink func(tab *collection.Table)
	}{
		{
			name: "trim",
			fill: func(tab *collection.Table) {
				tab.Reserve(nil, peak)
			},
			shrink: func(tab *collection.Table) {
				for i := range left {
					tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
				}
				tab.Trim(nil)
			},
		},
		{
			name: "compact",
			fill: func(tab *collection.Table) {
				for i := range peak {
					tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
				}
			},
			shrink: func(tab *collection.Table) {
				// Deleting most entries compacts the table.
				for i := range peak - left {
					tab.Delete(nil, heap.Number(float64(i)))
				}
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tab collection.Table
			tt.fill(&tab)
			_, before := collection.BlockPointerStorage(&tab)
			tt.shrink(&tab)
			n, after := collection.BlockPointerStorage(&tab)
			if after == before {
				t.Errorf("kept the storage of the block pointers for %d entries", peak)
			}
			if max := 16; n > max {
				t.Errorf("got room for %d block pointers, want at most %d", n, max)
			}
		})
	}
}

// TestQueue tests that a table from which the oldest entry is deleted for every new one finds
// its entries and keeps storage in proportion to them.
func TestQueue(t *testing.T) {
	const live = 1000
	var tab collection.Table
	var most int
	for i := range 100 * live {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
		if i >= live {
			tab.Delete(nil, heap.Number(float64(i-live)))
		}
		most = max(most, collection.EntryStorage(&tab))
	}
	if most > 3*live {
		t.Errorf("got storage for up to %d entries, want at most %d", most, 3*live)
	}
	if got := tab.Size(); got != live {
		t.Errorf("Size: got %d, want %d", got, live)
	}
	var missing int
	for i := 99 * live; i < 100*live; i++ {
		if !tab.Has(nil, heap.Number(float64(i))) {
			missing++
		}
	}
	if missing > 0 {
		t.Errorf("%d of the last %d keys are not found", missing, live)
	}
}

func TestDeletedUndefinedKey(t *testing.T) {
	for _, filler := range []int{0, 20} {
		var tab collection.Table
		for i := range filler {
			tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
		}
		tab.Set(nil, heap.Undefined, heap.Undefined)
		if !tab.Delete(nil, heap.Undefined) {
			t.Fatalf("filler %d: deleting undefined failed", filler)
		}
		if tab.Has(nil, heap.Undefined) {
			t.Errorf("filler %d: deleted undefined key is still present", filler)
		}
		clone := tab.Clone(nil)
		if clone.Has(nil, heap.Undefined) {
			t.Errorf("filler %d: clone contains deleted undefined key", filler)
		}
		tab.Set(nil, heap.Undefined, heap.Undefined)
		if v, ok := tab.Get(nil, heap.Undefined); !ok || !v.IsUndefined() {
			t.Errorf("filler %d: reinserted undefined key is missing or has the wrong value", filler)
		}
		c := tab.Start()
		for range filler {
			tab.Next(nil, &c)
		}
		if k, v, ok := tab.Next(nil, &c); !ok || !k.IsUndefined() || !v.IsUndefined() {
			t.Errorf("filler %d: reinserted undefined entry is not last", filler)
		}
		if _, _, ok := tab.Next(nil, &c); ok {
			t.Errorf("filler %d: iteration returned a deleted entry", filler)
		}
	}
}

func TestCursorAfterFrontDeletes(t *testing.T) {
	var tab collection.Table
	for i := range 20 {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}
	c := tab.Start()
	tab.Next(nil, &c)
	tab.Next(nil, &c)
	// Too few deletions to compact the table: the deleted entries stay in place.
	for _, k := range []float64{0, 1, 2, 3, 4, 7, 5, 6} {
		tab.Delete(nil, heap.Number(k))
	}
	if got, want := rest(&tab, &c), seq(8, 20); !slices.Equal(got, want) {
		t.Errorf("after deleting the first entries: got %v, want %v", got, want)
	}
	tab.Clear()
	tab.Set(nil, heap.Number(1), heap.Undefined)
	tab.Set(nil, heap.Number(2), heap.Undefined)
	c = tab.Start()
	if got, want := rest(&tab, &c), []float64{1, 2}; !slices.Equal(got, want) {
		t.Errorf("after Clear: got %v, want %v", got, want)
	}
}

func TestTableAddAndKeys(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var tab collection.Table
	if keys := tab.Keys(nil); len(keys) != 0 {
		t.Fatalf("empty Keys = %v, want empty", keys)
	}

	negZero := heap.Number(math.Copysign(0, -1))
	nan := heap.Number(math.NaN())
	shortStr := cx.NewString("abc")
	longStr := cx.NewString("a string longer than sixteen bytes")
	obj := heap.ObjectValue(cx.NewObject(nil))
	bi := heap.BigIntFromInt64(99)

	// Add across small (unindexed) and indexed regimes, including duplicates.
	inputs := []heap.Value{
		negZero, heap.Number(0),
		nan, heap.Number(math.NaN()),
		shortStr, cx.NewString("abc"),
		longStr, cx.NewString("a string longer than sixteen bytes"),
		obj, obj,
		bi, heap.BigIntFromInt64(99),
	}
	for i := range 20 {
		inputs = append(inputs, heap.Number(float64(i+10)))
		inputs = append(inputs, heap.Number(float64(i+10)))
	}
	for _, k := range inputs {
		tab.Add(nil, k)
	}
	if err := collection.CheckInvariants(&tab); err != nil {
		t.Fatalf("CheckInvariants after Add: %v", err)
	}
	if got, want := tab.Size(), 26; got != want {
		t.Fatalf("Size = %d, want %d", got, want)
	}

	// Delete leading and middle keys and verify Keys preserves insertion order of live entries.
	tab.Delete(nil, heap.Number(0))
	tab.Delete(nil, longStr)
	tab.Delete(nil, heap.Number(15))
	if err := collection.CheckInvariants(&tab); err != nil {
		t.Fatalf("CheckInvariants after Delete: %v", err)
	}
	keys := tab.Keys(nil)
	if len(keys) != tab.Size() {
		t.Fatalf("len(Keys) = %d, want %d", len(keys), tab.Size())
	}
	c := tab.Start()
	for i, k := range keys {
		ck, _, ok := tab.Next(nil, &c)
		if !ok || !heap.SameValueZero(nil, k, ck) {
			t.Fatalf("Keys[%d] = %v, cursor = (%v, %t)", i, cx.DisplayString(k), cx.DisplayString(ck), ok)
		}
	}
	if _, _, ok := tab.Next(nil, &c); ok {
		t.Fatal("cursor had more entries than Keys")
	}

	// Keys polls periodically on large tables.
	var bigTab collection.Table
	for i := range poll.Interval + 10 {
		bigTab.Add(nil, heap.Number(float64(i)))
	}
	polls := 0
	bigKeys := bigTab.Keys(poll.Func(func() { polls++ }))
	if len(bigKeys) != poll.Interval+10 {
		t.Fatalf("len(bigKeys) = %d, want %d", len(bigKeys), poll.Interval+10)
	}
	if polls == 0 {
		t.Error("Keys did not call poll on large table")
	}
}

func TestAddNegativeZero(t *testing.T) {
	negZero := heap.Number(math.Copysign(0, -1))
	for _, filler := range []int{0, 20} {
		var tab collection.Table
		for i := range filler {
			tab.Add(nil, heap.Number(float64(i+1)))
		}
		tab.Add(nil, negZero)
		v, ok := tab.Get(nil, heap.Number(0))
		if !ok {
			t.Fatalf("filler %d: Get(0) not found", filler)
		}
		if !v.IsNumber() || v.Number() != 0 || math.Signbit(v.Number()) {
			t.Errorf("filler %d: stored value for Add(-0) = %v (signbit=%t), want +0", filler, v.Number(), math.Signbit(v.Number()))
		}
		c := tab.Start()
		for range filler {
			tab.Next(nil, &c)
		}
		k, val, ok := tab.Next(nil, &c)
		if !ok {
			t.Fatalf("filler %d: Next did not yield added entry", filler)
		}
		if math.Signbit(k.Number()) || math.Signbit(val.Number()) {
			t.Errorf("filler %d: Next yielded signbit key=%t value=%t, want both false", filler, math.Signbit(k.Number()), math.Signbit(val.Number()))
		}
	}
}

func TestGenerationChainBounded(t *testing.T) {
	t.Run("repeated Clear on empty table", func(t *testing.T) {
		var tab collection.Table
		c := tab.Start()
		for range 100_000 {
			tab.Clear()
		}
		if got := collection.GenerationChainLength(&c); got != 1 {
			t.Errorf("GenerationChainLength = %d, want 1", got)
		}
	})

	t.Run("repeated Add and Clear with idle cursor", func(t *testing.T) {
		var tab collection.Table
		c := tab.Start()
		k := heap.Number(1)
		for range 100_000 {
			tab.Add(nil, k)
			tab.Clear()
		}
		if got := collection.GenerationChainLength(&c); got > 2 {
			t.Errorf("GenerationChainLength = %d, want <= 2", got)
		}
		tab.Add(nil, heap.Number(42))
		got, _, ok := tab.Next(nil, &c)
		if !ok || got.Number() != 42 {
			t.Errorf("Next = (%v, %t), want (42, true)", got, ok)
		}
		if _, _, ok := tab.Next(nil, &c); ok {
			t.Errorf("expected cursor to be exhausted")
		}
	})

	t.Run("repeated Add and Delete with idle cursor", func(t *testing.T) {
		var tab collection.Table
		c := tab.Start()
		k := heap.Number(1)
		for range 100_000 {
			tab.Add(nil, k)
			tab.Delete(nil, k)
		}
		if got := collection.GenerationChainLength(&c); got > 2 {
			t.Errorf("GenerationChainLength = %d, want <= 2", got)
		}
		tab.Add(nil, heap.Number(99))
		got, _, ok := tab.Next(nil, &c)
		if !ok || got.Number() != 99 {
			t.Errorf("Next = (%v, %t), want (99, true)", got, ok)
		}
		if _, _, ok := tab.Next(nil, &c); ok {
			t.Errorf("expected cursor to be exhausted")
		}
	})

	t.Run("interleaved cursors across clears and deletions", func(t *testing.T) {
		var tab collection.Table
		tab.Add(nil, heap.Number(1))
		tab.Add(nil, heap.Number(2))
		c1 := tab.Start()
		if k, _, ok := tab.Next(nil, &c1); !ok || k.Number() != 1 {
			t.Fatalf("c1 step 1 = (%v, %t), want (1, true)", k, ok)
		}
		tab.Clear()
		tab.Add(nil, heap.Number(10))
		tab.Add(nil, heap.Number(20))
		c2 := tab.Start()
		if k, _, ok := tab.Next(nil, &c2); !ok || k.Number() != 10 {
			t.Fatalf("c2 step 1 = (%v, %t), want (10, true)", k, ok)
		}
		tab.Clear()
		tab.Add(nil, heap.Number(100))
		tab.Add(nil, heap.Number(200))

		for name, c := range map[string]*collection.Cursor{"c1": &c1, "c2": &c2} {
			var got []float64
			for {
				k, _, ok := tab.Next(nil, c)
				if !ok {
					break
				}
				got = append(got, k.Number())
			}
			if len(got) != 2 || got[0] != 100 || got[1] != 200 {
				t.Errorf("%s yielded %v, want [100 200]", name, got)
			}
		}
	})

	t.Run("NextPolled stops on long generation chain", func(t *testing.T) {
		var tab collection.Table
		// Keep one live entry and observe each generation so compactions cannot coalesce.
		tab.Add(nil, heap.Number(0))
		c := tab.Start()
		const rounds = poll.Interval + 100
		for range rounds {
			_ = tab.Start()
			for i := 1; i <= 8; i++ {
				tab.Add(nil, heap.Number(float64(i)))
			}
			for i := 1; i <= 8; i++ {
				tab.Delete(nil, heap.Number(float64(i)))
			}
		}
		type stop struct{}
		var stopped bool
		func() {
			defer func() {
				if _, ok := recover().(stop); ok {
					stopped = true
				}
			}()
			tab.Next(poll.Func(func() { panic(stop{}) }), &c)
		}()
		if !stopped {
			t.Errorf("NextPolled did not poll on long generation chain")
		}
	})

	t.Run("Coalesces unobserved compactions with live entry", func(t *testing.T) {
		var tab collection.Table
		tab.Add(nil, heap.Number(0))
		c := tab.Start()
		for range 100000 {
			for i := 1; i <= 8; i++ {
				tab.Add(nil, heap.Number(float64(i)))
			}
			for i := 1; i <= 8; i++ {
				tab.Delete(nil, heap.Number(float64(i)))
			}
		}
		if got := collection.GenerationChainLength(&c); got > 2 {
			t.Errorf("GenerationChainLength = %d, want <= 2", got)
		}
		k, _, ok := tab.Next(nil, &c)
		if !ok || k.Number() != 0 {
			t.Errorf("Next = (%v, %v), want (0, true)", k, ok)
		}
		if _, _, ok := tab.Next(nil, &c); ok {
			t.Error("expected end of iteration")
		}
	})

	t.Run("Coalesces unobserved compactions removing surviving entries", func(t *testing.T) {
		var tab collection.Table
		for i := range 20 {
			tab.Add(nil, heap.Number(float64(i)))
		}
		c := tab.Start()
		// Advance past 0, 1, 2 (cursor now sits at index 3, key 3).
		for want := range 3 {
			k, _, ok := tab.Next(nil, &c)
			if !ok || int(k.Number()) != want {
				t.Fatalf("Next = (%v, %v), want (%d, true)", k, ok, want)
			}
		}
		// Trigger multiple unobserved compactions deleting entries both before and after cursor.
		for _, del := range [][]int{
			{0, 2, 4, 6, 8, 10, 12, 14, 16, 18},
			{1, 5, 9, 13, 17},
			{3, 11},
		} {
			for _, k := range del {
				tab.Delete(nil, heap.Number(float64(k)))
			}
			for i := 100; i < 110; i++ {
				tab.Add(nil, heap.Number(float64(i)))
			}
			for i := 100; i < 110; i++ {
				tab.Delete(nil, heap.Number(float64(i)))
			}
		}
		tab.Add(nil, heap.Number(200))
		if got := collection.GenerationChainLength(&c); got > 2 {
			t.Errorf("GenerationChainLength = %d, want <= 2", got)
		}
		var got []int
		for {
			k, _, ok := tab.Next(nil, &c)
			if !ok {
				break
			}
			got = append(got, int(k.Number()))
		}
		want := []int{7, 15, 19, 200}
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("got[%d] = %d, want %d (full %v)", i, got[i], want[i], got)
			}
		}
	})
}

func TestBigIntKeysHashAndAllocs(t *testing.T) {
	maxI64Plus1 := new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))
	minI64Minus1 := new(big.Int).Sub(big.NewInt(math.MinInt64), big.NewInt(1))
	multiPos := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(42))
	multiNeg := new(big.Int).Neg(multiPos)
	hugePos := new(big.Int).Lsh(big.NewInt(1), 4096)

	nums := []*big.Int{
		big.NewInt(0),
		big.NewInt(1),
		big.NewInt(-1),
		big.NewInt(math.MinInt64),
		big.NewInt(math.MaxInt64),
		maxI64Plus1,
		minI64Minus1,
		multiPos,
		multiNeg,
		hugePos,
	}

	var tab collection.Table
	// Populate enough filler entries to force indexed open-addressing mode.
	for i := range 20 {
		tab.Set(nil, heap.Number(float64(i)), heap.Number(float64(i)))
	}
	for i, n := range nums {
		tab.Set(nil, heap.NewBigInt(nil, new(big.Int).Set(n)), heap.Number(float64(100+i)))
	}

	// Look up each key with a freshly allocated *big.Int to verify hash and equality consistency.
	for i, n := range nums {
		probe := heap.NewBigInt(nil, new(big.Int).Set(n))
		got, ok := tab.Get(nil, probe)
		if !ok || got.Number() != float64(100+i) {
			t.Errorf("Get(%s) = (%v, %t), want (%d, true)", n.String(), got, ok, 100+i)
		}
		if !tab.Has(nil, probe) {
			t.Errorf("Has(%s) = false, want true", n.String())
		}
	}

	// Distinct signs must not collide to the same entry.
	if got, ok := tab.Get(nil, heap.NewBigInt(nil, new(big.Int).Neg(hugePos))); ok {
		t.Errorf("Get(-hugePos) = (%v, true), want absent", got)
	}

	// Verify multi-word BigInt lookup allocates zero bytes on the heap.
	probeHuge := heap.NewBigInt(nil, new(big.Int).Set(hugePos))
	allocs := testing.AllocsPerRun(100, func() {
		if _, ok := tab.Get(nil, probeHuge); !ok {
			t.Fatal("probeHuge not found")
		}
	})
	if allocs != 0 {
		t.Errorf("AllocsPerRun(Table.Get(multiWordBigInt)) = %v, want 0", allocs)
	}

	// Delete and re-check absence.
	if !tab.Delete(nil, probeHuge) {
		t.Error("Delete(probeHuge) = false, want true")
	}
	if tab.Has(nil, probeHuge) {
		t.Error("Has(probeHuge) after Delete = true, want false")
	}
}

func TestSlotCount(t *testing.T) {
	limit := collection.MaxEntries()
	if got := collection.SlotCount(limit); got != 2*limit || got > 1<<26 {
		t.Errorf("slot count at limit = %d, want %d and at most 2^26", got, 2*limit)
	}
	if got := collection.SlotCount(limit/2 + 1); got != 2*limit {
		t.Errorf("rounded slot count = %d, want %d", got, 2*limit)
	}
	for _, n := range []int{limit + 1, 1<<29 + 1, 1 << 30, math.MaxInt} {
		if got := collection.SlotCount(n); got != 0 {
			t.Errorf("SlotCount(%d) = %d, want 0", n, got)
		}
	}
}

func TestReserveLimit(t *testing.T) {
	var tab collection.Table
	tab.Add(nil, heap.True)
	if tab.Reserve(nil, collection.MaxEntries()+1) {
		t.Error("accepted an oversized reservation")
	}
	if !tab.Has(nil, heap.True) || tab.Size() != 1 {
		t.Error("failed reservation changed the table")
	}
}

func TestPrevGenCollectedAfterIteratorFinishes(t *testing.T) {
	const n = 500000
	var tab collection.Table
	for i := range n {
		tab.Set(nil, heap.Number(float64(i)), heap.Undefined)
	}

	var weakRemoved weak.Pointer[int32]
	func() {
		cur := tab.Start()
		// Step once so cur observes gen, then delete most entries to force compaction
		// that creates prevGen.removed.
		if _, _, ok := tab.Next(nil, &cur); !ok {
			t.Fatal("initial cursor step failed")
		}
		for i := 1; i < n-1; i++ {
			tab.Delete(nil, heap.Number(float64(i)))
		}
		weakRemoved = collection.WeakPrevGenRemoved(&tab)
		if weakRemoved.Value() == nil {
			t.Fatal("expected prevGen.removed to be populated while cursor is alive")
		}
		// Exhaust the cursor and let it go out of scope.
		for {
			if _, _, ok := tab.Next(nil, &cur); !ok {
				break
			}
		}
	}()

	// Without any further mutations on tab, GC must reclaim prevGen and its removed slice.
	for range 20 {
		runtime.GC()
		if weakRemoved.Value() == nil {
			break
		}
	}
	if weakRemoved.Value() != nil {
		t.Error("Table.prevGen.removed is still retained after all iterators finished")
	}
	runtime.KeepAlive(&tab)
}

func TestLazySlotsAndTombstoneSlack(t *testing.T) {
	// Object-only indexed table does not allocate slots.
	var objTab collection.Table
	for range 32 {
		o := heap.NewObject(nil)
		objTab.Set(nil, heap.RawObjectValue(o), heap.True)
	}
	if got := collection.SlotLen(&objTab); got != 0 {
		t.Errorf("object-only indexed table SlotLen = %d, want 0", got)
	}
	if objTab.Has(nil, heap.Number(1)) {
		t.Error("object-only table unexpectedly matched number key")
	}
	// First hashed key allocates slots lazily.
	objTab.Set(nil, heap.Number(1), heap.True)
	if got := collection.SlotLen(&objTab); got == 0 {
		t.Error("expected slots to be allocated on first hashed key")
	}

	// Alternating delete/set near MaxEntries does not compact on every set.
	prev := heap.SetMaxValueSliceLen(128)
	defer heap.SetMaxValueSliceLen(prev)

	var tab collection.Table
	for i := range 128 {
		if !tab.Set(nil, heap.Number(float64(i)), heap.Number(float64(i))) {
			t.Fatalf("Set(%d) failed", i)
		}
	}
	cur := tab.Start()
	for i := range 16 {
		tab.Delete(nil, heap.Number(float64(i)))
		if !tab.Set(nil, heap.Number(float64(1000+i)), heap.Number(float64(i))) {
			t.Fatalf("Set(%d) near MaxEntries failed", 1000+i)
		}
	}
	if err := collection.CheckInvariants(&tab); err != nil {
		t.Errorf("CheckInvariants failed: %v", err)
	}
	if got := collection.GenerationChainLength(&cur); got > 2 {
		t.Errorf("GenerationChainLength = %d, want <= 2 (bounded tombstone slack should avoid per-set compaction)", got)
	}
}
