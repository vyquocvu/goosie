// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestAtomicsWaitFastPathAllocs(t *testing.T) {
	cx := newTestContext(t)
	sab := cx.NewArrayBufferObject(cx.Intrinsic(heap.IntrinsicSharedArrayBufferPrototype), 16, -1, true)
	taObj := cx.NewTypedArrayObject(cx.Intrinsic(heap.IntrinsicObjectPrototype), element.Int32, sab, 0, 4)
	ta := heap.ObjectExtState(taObj).(*heap.TypedArray)

	// Warm up interned strings.
	v, isPromise := cx.Wait(ta, 0, 1, 100, false)
	if isPromise || v.String() != "not-equal" {
		t.Fatalf("Wait(mismatch) = (%q, %t), want (\"not-equal\", false)", v.String(), isPromise)
	}
	v, isPromise = cx.Wait(ta, 0, 0, 0, false)
	if isPromise || v.String() != "timed-out" {
		t.Fatalf("Wait(timeout=0) = (%q, %t), want (\"timed-out\", false)", v.String(), isPromise)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		r, p := cx.Wait(ta, 0, 1, 100, false)
		if p || r.String() != "not-equal" {
			t.Fatalf("unexpected mismatch result: (%q, %t)", r.String(), p)
		}
	}); allocs != 0 {
		t.Errorf("Wait(mismatch) allocs = %v, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		r, p := cx.Wait(ta, 0, 0, 0, false)
		if p || r.String() != "timed-out" {
			t.Fatalf("unexpected timeout=0 result: (%q, %t)", r.String(), p)
		}
	}); allocs != 0 {
		t.Errorf("Wait(timeout=0) allocs = %v, want 0", allocs)
	}
}
