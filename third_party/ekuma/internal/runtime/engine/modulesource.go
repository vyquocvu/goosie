// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// NewModuleSourceObject returns a module source object with the prototype proto whose
// [[ModuleSourceClassName]] is className.
func (cx *ExecutionContext) NewModuleSourceObject(proto *heap.Object, className string) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassModuleSource, className)
}

// ModuleSourceClassName returns the [[ModuleSourceClassName]] of v. ok is false when v has
// no such slot.
func (ag *agent) ModuleSourceClassName(v heap.Value) (name string, ok bool) {
	if !v.IsObject() || heap.ObjectClass(heap.ValueRawObject(v)) != heap.ClassModuleSource {
		return "", false
	}
	return heap.ObjectExtState(heap.ValueRawObject(v)).(string), true
}
