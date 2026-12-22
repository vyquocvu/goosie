// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"runtime"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestMapRoomBeyondGrowthBoundary(t *testing.T) {
	// One element past a full growth must not require a nearly full copy.
	const n = 16*heap.MaxPresizedElems + 1
	first := heap.MapRoom(n, heap.MaxPresizedElems)
	next := heap.MapRoom(n, 16*first)
	if want := heap.MaxPresizedElems + 1; next != want {
		t.Errorf("intermediate capacity = %d, want %d", next, want)
	}
}

func TestArrayBuilderReleasesBoxedPrefix(t *testing.T) {
	r := heap.NewTestArrayRealm()
	var ref weak.Pointer[heap.Object]
	func() {
		obj := heap.NewObject(heap.RealmObjectShape(r))
		ref = weak.Make(obj)
		b := heap.RealmNewArrayBuilder(r, 2*heap.MaxPresizedElems)
		for range 2 * heap.MaxPresizedElems {
			if !b.Append(heap.ObjectValue(obj)) {
				t.Fatal("could not build array")
			}
		}
		runtime.KeepAlive(b.Array(2 * heap.MaxPresizedElems))
	}()
	for range 10 {
		runtime.GC()
		if ref.Value() == nil {
			return
		}
	}
	t.Error("idle array storage retained a mapped object")
}
