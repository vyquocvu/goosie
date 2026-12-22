// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"math/big"
	"strconv"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestCopyStringAllocs(t *testing.T) {
	r1, r2 := heap.NewTestTwoRealms()

	short := heap.RealmShortString(r1, "hello")
	copied := r2.CopyString(short)
	if copied.String() != "hello" {
		t.Fatalf("CopyString(short) = %q, want \"hello\"", copied.String())
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = r2.CopyString(short)
	}); allocs != 0 {
		t.Errorf("CopyString(short) allocs = %v, want 0", allocs)
	}
}

func TestDisplayBigIntLarge(t *testing.T) {
	for _, bitLen := range []int{4097, 4098, 4099, 4100, 8192} {
		for _, neg := range []bool{false, true} {
			x := new(big.Int).Lsh(big.NewInt(1), uint(bitLen-1))
			// Set a recognizable bit pattern below the top bit.
			pattern := new(big.Int).SetUint64(0x123456789abcdef0)
			pattern.Lsh(pattern, uint(bitLen-65))
			x.Or(x, pattern)
			if neg {
				x.Neg(x)
			}
			lead := new(big.Int).Rsh(new(big.Int).Abs(x), uint(bitLen-64)&^3)
			sign := ""
			if neg {
				sign = "-"
			}
			want := sign + "0x" + lead.Text(16) + "... (" + strconv.Itoa(bitLen) + " bits)"
			v := heap.NewBigInt(nil, x)
			if got := heap.DisplayString(v); got != want {
				t.Errorf("DisplayString(bitLen=%d, neg=%t) = %q, want %q", bitLen, neg, got, want)
			}
		}
	}

	huge := heap.NewBigInt(nil, new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 5000)))
	if allocs := testing.AllocsPerRun(100, func() {
		_ = heap.DisplayString(huge)
	}); allocs > 1 {
		t.Errorf("DisplayString(huge BigInt) allocs = %v, want <= 1", allocs)
	}
}

func TestArrayPackingViaPushAndArrayWithRoom(t *testing.T) {
	r := &heap.RealmPart{
		Space: &heap.Space{},
	}
	heap.SpaceInitPrimitiveShapes(r.Space)
	heap.RealmInitCorePrototypes(r, heap.Native{})

	// Start with 3 boxed elements (non-threshold initial cap) and push integers past 2*PackedIntThreshold
	// so at least one slice growth occurs at or above PackedIntThreshold regardless of architecture size classes.
	a := heap.NewArray(heap.RealmArrayShape(r), []heap.Value{
		heap.Number(1),
		heap.Number(2),
		heap.Number(3),
	})
	pushLen := 2*heap.PackedIntThreshold + 1
	for i := 3; i < pushLen; i++ {
		if !heap.ObjectAppendElem(a, heap.Number(float64(i))) {
			t.Fatalf("AppendElem(%d) failed", i)
		}
		heap.ObjectRaw(a).SetLength(uint32(i + 1))
	}
	if !heap.ObjectRaw(a).IsPackedInts() {
		t.Errorf("array grown via push from 3 elements: IsPackedInts() = false (IsPackedNums() = %t), want true", heap.ObjectRaw(a).IsPackedNums())
	}

	// ArrayBuilder.ArrayWithRoom returns packed storage directly when length equals n.
	n := heap.PackedIntThreshold
	b := heap.RealmNewArrayBuilder(r, n)
	for i := range n {
		b.Append(heap.Number(float64(i)))
	}
	built := b.ArrayWithRoom(uint32(n))
	if !heap.ObjectRaw(built).IsPackedInts() {
		t.Errorf("ArrayBuilder.ArrayWithRoom(%d): IsPackedInts() = false, want true", n)
	}
}

type fakeAllocCounter uint64

func (f *fakeAllocCounter) AllocsBytes() uint64 {
	*f += 25
	return uint64(*f)
}

func TestPollerWatchdog(t *testing.T) {
	var p heap.Poller
	counter := fakeAllocCounter(100)
	heap.PollerStartPollWatchdog(&p, 3, &counter)
	p.Poll()
	p.Poll()
	p.Poll()
	if !heap.PollerInterrupted(&p) {
		t.Error("expected Poller.Interrupted() after reaching poll limit")
	}
	polls, maxGap := heap.PollerStopPollWatchdog(&p)
	if polls != 3 {
		t.Errorf("polls = %d, want 3", polls)
	}
	if maxGap != 25 {
		t.Errorf("maxGap = %d, want 25", maxGap)
	}
}
