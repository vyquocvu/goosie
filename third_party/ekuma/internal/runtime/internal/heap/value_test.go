// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// TestKindOrder checks that each comparison of kinds by their order selects the kinds it stands
// for, so that a new kind fails here until it is classified and placed.
func TestKindOrder(t *testing.T) {
	for k := range heap.KindCount {
		// untracked: weak tables do not track a value of k (isWeakPrimitive, k <= KindTrue).
		// falsy: ToBoolean of a value of k is false unless k is KindNumber (the ToBoolean
		// shortcuts of the interpreter, k <= KindFalse).
		// object: a value of k is an object (Value.IsObject, k >= KindFirstObject).
		// truthyObject: a value of k is an object whose ToBoolean is true (the ToBoolean
		// shortcuts of the interpreter, k >= KindObject).
		var untracked, falsy, object, truthyObject bool
		switch k {
		case heap.KindUndefined, heap.KindNumber, heap.KindNull, heap.KindFalse:
			untracked, falsy = true, true
		case heap.KindTrue:
			untracked = true
		case heap.KindString, heap.KindSymbol, heap.KindBigInt, heap.KindHole, heap.KindAccessor:
		case heap.KindHTMLDDA:
			object = true
		case heap.KindObject, heap.KindArray, heap.KindFunction:
			object, truthyObject = true, true
		default:
			t.Errorf("kind %d is not classified", k)
			continue
		}
		if got := k <= heap.KindTrue; got != untracked {
			t.Errorf("kind %d: k <= KindTrue is %t, want %t", k, got, untracked)
		}
		if got := k <= heap.KindFalse; got != falsy {
			t.Errorf("kind %d: k <= KindFalse is %t, want %t", k, got, falsy)
		}
		if got := k >= heap.KindFirstObject; got != object {
			t.Errorf("kind %d: k >= KindFirstObject is %t, want %t", k, got, object)
		}
		if got := k >= heap.KindObject; got != truthyObject {
			t.Errorf("kind %d: k >= KindObject is %t, want %t", k, got, truthyObject)
		}
	}
}

func TestValueObjectAndSymbol(t *testing.T) {
	sp := &heap.Space{}
	r := &heap.RealmPart{
		Space: sp,
	}
	heap.RealmInitCorePrototypes(r, heap.Native{})

	obj := heap.NewObject(heap.RealmObjectShape(r))
	objVal := heap.ObjectValue(obj)
	sym := sp.NewSymbol("s", true)
	symVal := heap.ObjectValue(sym)
	shortStr := r.NewString("abc")
	longStr := r.NewString("0123456789")

	if got := objVal.Object(); got != obj {
		t.Errorf("objVal.Object() = %p, want %p", got, obj)
	}
	if got := objVal.Symbol(); got != nil {
		t.Errorf("objVal.Symbol() = %p, want nil", got)
	}
	if got := symVal.Symbol(); got != sym {
		t.Errorf("symVal.Symbol() = %p, want %p", got, sym)
	}

	nonObjects := []struct {
		name string
		v    heap.Value
	}{
		{
			name: "undefined",
			v:    heap.Undefined,
		},
		{
			name: "null",
			v:    heap.Null,
		},
		{
			name: "bool",
			v:    heap.True,
		},
		{
			name: "number",
			v:    heap.Number(1),
		},
		{
			name: "bigint",
			v:    heap.BigIntFromInt64(1),
		},
		{
			name: "shortString",
			v:    shortStr,
		},
		{
			name: "longString",
			v:    longStr,
		},
		{
			name: "symbol",
			v:    symVal,
		},
	}
	for _, tc := range nonObjects {
		if got := tc.v.Object(); got != nil {
			t.Errorf("%s.Object() = %p, want nil", tc.name, got)
		}
	}

	if got := heap.ValueMaterializeString(shortStr).String(); got != "abc" {
		t.Errorf("shortStr.MaterializeString().String() = %q, want %q", got, "abc")
	}
	if got := heap.ValueMaterializeString(longStr); got != heap.ValueRawObject(longStr) {
		t.Errorf("longStr.MaterializeString() = %p, want %p", got, heap.ValueRawObject(longStr))
	}
}
