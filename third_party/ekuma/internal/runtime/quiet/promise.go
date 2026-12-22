// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func (q Context) ResolutionThen(p *heap.Object, v heap.Value) (heap.Value, bool) {
	if heap.ValueRawObject(v) == p {
		// The self-resolution TypeError records the frame.
		return heap.Undefined, false
	}
	return q.PromiseThen(v)
}

// PromiseThen returns the then property used by promise resolution, or undefined for a primitive.
func (q Context) PromiseThen(v heap.Value) (heap.Value, bool) {
	if !v.IsObject() {
		return heap.Undefined, true
	}
	return q.GetVWithoutCall(v, q.realm.Key(heap.KeyThen))
}
