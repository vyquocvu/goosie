// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// NewInstance returns a new empty ordinary instance with prototype proto, which may be nil.
func (cx *ExecutionContext) NewInstance(proto *heap.Object) *heap.Object {
	return heap.NewInstance(heap.RealmShapeFor(cx.realmPart, proto))
}

// NewOrdinaryObject returns a new empty ordinary object whose prototype is %Object.prototype%.
func (cx *ExecutionContext) NewOrdinaryObject() *heap.Object {
	return heap.NewObject(heap.RealmObjectShape(&cx.realm.realmPart))
}

// indexStringCount is the number of the smallest array indices whose strings are shared.
const indexStringCount = 1024

// indexString returns the string of the array index i.
func (cx *ExecutionContext) indexString(i uint32) heap.Value {
	if i < 10 {
		return heap.Character(byte('0' + i))
	}
	if i >= indexStringCount {
		return cx.newIndexString(i)
	}
	t := heap.SpaceIndexStrings(cx.space)
	if int(i) >= len(t) {
		t = append(t, make([]heap.Value, int(i)+1-len(t))...)
		t = t[:cap(t)]
		heap.SpaceSetIndexStrings(cx.space, t)
	}
	if v := t[i]; !v.IsUndefined() {
		return v
	}
	v := heap.SpaceInternIndexString(cx.space, i)
	t[i] = v
	return v
}

// newIndexString returns a new string of the array index i, which is at least 10.
func (cx *ExecutionContext) newIndexString(i uint32) heap.Value {
	v := cx.NewString(wtf8.String(strconv.FormatUint(uint64(i), 10)))
	if !heap.ValueIsShortString(v) {
		heap.ObjectSetArrayIndex(heap.ValueRawObject(v), i)
	}
	return v
}

// stringKey returns the property key for the string o.
func (cx *ExecutionContext) stringKey(o *heap.Object) *heap.Object {
	if heap.ObjectIsInterned(o) {
		return o
	}
	if k, ok := heap.ObjectCachedKey(o); ok {
		return k
	}
	k := cx.Intern(o.String())
	heap.ObjectSetExtState(o, k)
	return k
}
