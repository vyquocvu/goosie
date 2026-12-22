// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package waiterlist_test

import (
	"math"
	"runtime"
	"slices"
	"testing"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/waiterlist"
)

// TestCollectedWaiters checks that the waiters that only the lists refer to are collected, and
// that a sweep and RemoveFirst skip them.
func TestCollectedWaiters(t *testing.T) {
	// 40 waiters are added below. The first 32 of them fill the list to its first sweep.
	for _, c := range []struct {
		name string

		// dropAt is the number of the waiters that are added before the odd ones are collected.
		dropAt int
	}{
		{
			name:   "sweep",
			dropAt: 32,
		},
		{
			name:   "RemoveFirst",
			dropAt: 40,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			var lists waiterlist.Lists[int]
			var held []*waiterlist.Waiter[int]
			var dropped []weak.Pointer[waiterlist.Waiter[int]]
			add := func(i int) {
				w := &waiterlist.Waiter[int]{
					Data: i,
				}
				lists.Add(4, w)
				if i < c.dropAt && i%2 != 0 {
					dropped = append(dropped, weak.Make(w))
					return
				}
				held = append(held, w)
			}
			for i := range c.dropAt {
				add(i)
			}
			deadline := time.Now().Add(10 * time.Second)
			for slices.ContainsFunc(dropped, func(w weak.Pointer[waiterlist.Waiter[int]]) bool {
				return w.Value() != nil
			}) {
				if time.Now().After(deadline) {
					t.Fatal("the dropped waiters were not collected")
				}
				runtime.GC()
			}
			for i := c.dropAt; i < 40; i++ {
				add(i)
			}

			got := lists.RemoveFirst(4, 5)
			if lists.Remove(got[0]) {
				t.Error("Remove of a removed waiter: got true, want false")
			}
			// The waiters must be removed at their new positions.
			if !lists.Remove(held[8]) {
				t.Error("Remove: got false, want true")
			}
			got = append(got, lists.RemoveFirst(4, math.Inf(1))...)
			if want := slices.Delete(slices.Clone(held), 8, 9); !slices.Equal(got, want) {
				t.Errorf("got %d waiters, want %d others in their order", len(got), len(want))
			}
			runtime.KeepAlive(held)
		})
	}
}

func waitForCollected(t *testing.T, dropped []weak.Pointer[waiterlist.Waiter[int]]) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for slices.ContainsFunc(dropped, func(w weak.Pointer[waiterlist.Waiter[int]]) bool {
		return w.Value() != nil
	}) {
		if time.Now().After(deadline) {
			t.Fatal("the dropped waiters were not collected")
		}
		runtime.GC()
	}
}

func TestSweepReclaimsUntouchedIndicesAndCompactsMap(t *testing.T) {
	var lists waiterlist.Lists[int]
	var dropped []weak.Pointer[waiterlist.Waiter[int]]

	const n = 128
	for i := range n {
		w := &waiterlist.Waiter[int]{
			Data: i,
		}
		lists.Add(i*4, w)
		dropped = append(dropped, weak.Make(w))
	}
	if got := lists.Len(); got != n {
		t.Errorf("Len before GC = %d, want %d", got, n)
	}

	waitForCollected(t, dropped)

	// Sweep reclaims all untouched indices and resets the empty map to nil.
	lists.Sweep()
	if got := lists.Len(); got != 0 {
		t.Errorf("Len after Sweep = %d, want 0", got)
	}
	if lists.HasMap() {
		t.Error("HasMap after Sweep = true, want false")
	}
	if got := lists.Peak(); got != 0 {
		t.Errorf("Peak after Sweep = %d, want 0", got)
	}

	// Sparse survival compacts the map and reduces Peak.
	var kept []*waiterlist.Waiter[int]
	dropped = dropped[:0]
	for i := range n {
		w := &waiterlist.Waiter[int]{
			Data: i,
		}
		lists.Add(i*4, w)
		if i < 4 {
			kept = append(kept, w)
		} else {
			dropped = append(dropped, weak.Make(w))
		}
	}
	waitForCollected(t, dropped)
	lists.Sweep()
	if got := lists.Len(); got != len(kept) {
		t.Errorf("Len after sparse Sweep = %d, want %d", got, len(kept))
	}
	if got := lists.Peak(); got != len(kept) {
		t.Errorf("Peak after sparse Sweep = %d, want %d", got, len(kept))
	}
	runtime.KeepAlive(kept)
}

func TestAddAmortizedSweepReclaimsUntouchedIndices(t *testing.T) {
	var lists waiterlist.Lists[int]
	var dropped []weak.Pointer[waiterlist.Waiter[int]]

	const batch = 64
	for i := range batch {
		w := &waiterlist.Waiter[int]{
			Data: i,
		}
		lists.Add(i*4, w)
		dropped = append(dropped, weak.Make(w))
	}
	waitForCollected(t, dropped)

	// Adding one waiter after batch additions triggers the amortized full sweep.
	survivor := &waiterlist.Waiter[int]{
		Data: 999,
	}
	lists.Add(10000, survivor)
	if got := lists.Len(); got != 1 {
		t.Errorf("Len after amortized sweep = %d, want 1", got)
	}
	if !lists.Remove(survivor) {
		t.Error("Remove(survivor) = false, want true")
	}
	if lists.HasMap() {
		t.Error("HasMap after removing last waiter = true, want false")
	}
}

func TestSingleIndexPartialDrainCompacts(t *testing.T) {
	const n = 256

	t.Run("Remove", func(t *testing.T) {
		var lists waiterlist.Lists[int]
		waiters := make([]*waiterlist.Waiter[int], n)
		for i := range n {
			waiters[i] = &waiterlist.Waiter[int]{
				Data: i,
			}
			lists.Add(0, waiters[i])
		}
		for i := range n - 1 {
			if !lists.Remove(waiters[i]) {
				t.Fatalf("Remove(%d) = false, want true", i)
			}
		}
		if got := lists.ListBackingCap(0); got >= 64 {
			t.Errorf("ListBackingCap after Remove drain = %d, want < 64", got)
		}
		rem := lists.RemoveFirst(0, math.Inf(1))
		if len(rem) != 1 || rem[0] != waiters[n-1] {
			t.Errorf("remaining waiter = %v, want [%v]", rem, waiters[n-1])
		}
		if lists.HasMap() {
			t.Error("HasMap after draining last waiter = true, want false")
		}
	})

	t.Run("RemoveFirst", func(t *testing.T) {
		var lists waiterlist.Lists[int]
		waiters := make([]*waiterlist.Waiter[int], n)
		for i := range n {
			waiters[i] = &waiterlist.Waiter[int]{
				Data: i,
			}
			lists.Add(0, waiters[i])
		}
		got := lists.RemoveFirst(0, n-1)
		if len(got) != n-1 {
			t.Errorf("RemoveFirst count = %d, want %d", len(got), n-1)
		}
		if gotCap := lists.ListBackingCap(0); gotCap >= 64 {
			t.Errorf("ListBackingCap after RemoveFirst partial drain = %d, want < 64", gotCap)
		}
		rem := lists.RemoveFirst(0, math.Inf(1))
		if len(rem) != 1 || rem[0] != waiters[n-1] {
			t.Errorf("remaining waiter = %v, want [%v]", rem, waiters[n-1])
		}
		if lists.HasMap() {
			t.Error("HasMap after draining last waiter = true, want false")
		}
	})
}
