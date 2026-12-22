// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/collection"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// mapIterator is the state of a Map Iterator object.
type mapIterator struct {
	// table is nil once the iterator is done.
	table  *collection.Table
	cursor collection.Cursor
	kind   IterationKind
}

// NewMapIterator returns a map iterator over table.
func NewMapIterator(table *collection.Table, kind IterationKind) *mapIterator {
	return &mapIterator{
		table:  table,
		cursor: table.Start(),
		kind:   kind,
	}
}

// Release clears the table and cursor references once the iterator is exhausted.
func (it *mapIterator) Release() {
	it.table = nil
	it.cursor = collection.Cursor{}
}

// setIterator is the state of a Set Iterator object.
type setIterator struct {
	// table is nil once the iterator is done.
	table  *collection.Table
	cursor collection.Cursor
	kind   IterationKind
}

// NewSetIterator returns a set iterator over table.
func NewSetIterator(table *collection.Table, kind IterationKind) *setIterator {
	return &setIterator{
		table:  table,
		cursor: table.Start(),
		kind:   kind,
	}
}

// Release clears the table and cursor references once the iterator is exhausted.
func (it *setIterator) Release() {
	it.table = nil
	it.cursor = collection.Cursor{}
}

// MapData returns the [[MapData]] of this, or nil when this is not a Map object.
func MapData(this heap.Value) *collection.Table {
	if o := this.Object(); o != nil && heap.ObjectClass(o) == heap.ClassMap {
		t, _ := heap.ObjectExtState(o).(*collection.Table)
		return t
	}
	return nil
}

// SetData returns the [[SetData]] of this, or nil when this is not a Set object.
func SetData(this heap.Value) *collection.Table {
	if o := this.Object(); o != nil && heap.ObjectClass(o) == heap.ClassSet {
		t, _ := heap.ObjectExtState(o).(*collection.Table)
		return t
	}
	return nil
}

// NewMapObject returns a Map object with the prototype proto whose [[MapData]] is data.
func (q Context) NewMapObject(proto *heap.Object, data *collection.Table) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(q.realm, proto), heap.ClassMap, data)
}

// NewSetObject returns a Set object with the prototype proto whose [[SetData]] is data.
func (q Context) NewSetObject(proto *heap.Object, data *collection.Table) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(q.realm, proto), heap.ClassSet, data)
}

// iterationUnobservable reports whether iterating the Map or Set o calls the method iter as its
// @@iterator, which proto holds, and the method next, which iterProto holds.
func iterationUnobservable(q Context, o, proto, iter, iterProto, next *heap.Object) bool {
	return q.inheritsMethod(o, proto, q.wellKnownSymbol(heap.SymbolIterator), iter) && q.hasOwnMethod(iterProto, q.key(heap.KeyNext), next)
}

// NewMapCopy returns the Map that the constructor makes with proto from iterable when that calls
// the original methods of a Map only. It reports false otherwise.
func NewMapCopy(q Context, proto *heap.Object, iterable heap.Value) (*heap.Object, bool) {
	src := MapData(iterable)
	if src == nil || proto != q.intrinsic(heap.IntrinsicMapPrototype) {
		return nil, false
	}
	if !q.hasOwnMethod(proto, q.key(heap.KeySet), q.intrinsic(heap.IntrinsicMapPrototypeSet)) {
		return nil, false
	}
	if !iterationUnobservable(q, iterable.Object(), proto, q.intrinsic(heap.IntrinsicMapPrototypeEntries), q.intrinsic(heap.IntrinsicMapIteratorPrototype), q.intrinsic(heap.IntrinsicMapIteratorPrototypeNext)) {
		return nil, false
	}
	return q.NewMapObject(proto, src.Clone(q.realm)), true
}

// NewSetCopy returns the Set that the constructor makes with proto from iterable when that calls
// the original methods of a Set only. It reports false otherwise.
func NewSetCopy(q Context, proto *heap.Object, iterable heap.Value) (*heap.Object, bool) {
	src := SetData(iterable)
	if src == nil || proto != q.intrinsic(heap.IntrinsicSetPrototype) {
		return nil, false
	}
	if !q.hasOwnMethod(proto, q.key(heap.KeyAdd), q.intrinsic(heap.IntrinsicSetPrototypeAdd)) {
		return nil, false
	}
	if !iterationUnobservable(q, iterable.Object(), proto, q.intrinsic(heap.IntrinsicSetPrototypeValues), q.intrinsic(heap.IntrinsicSetIteratorPrototype), q.intrinsic(heap.IntrinsicSetIteratorPrototypeNext)) {
		return nil, false
	}
	return q.NewSetObject(proto, src.Clone(q.realm)), true
}

func MapDeleteKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := MapData(this); t != nil {
		return heap.Bool(t.Delete(q.realm, k)), true
	}
	return heap.Undefined, false
}

func MapGetKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := MapData(this); t != nil {
		v, _ := t.Get(q.realm, k)
		return v, true
	}
	return heap.Undefined, false
}

func MapHasKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := MapData(this); t != nil {
		return heap.Bool(t.Has(q.realm, k)), true
	}
	return heap.Undefined, false
}

func MapSetKernel(q Context, this, k, v heap.Value) (heap.Value, bool) {
	if t := MapData(this); t != nil && t.Set(q.realm, k, v) {
		return this, true
	}
	return heap.Undefined, false
}

func MapSizeKernel(q Context, this heap.Value) (heap.Value, bool) {
	if t := MapData(this); t != nil {
		return heap.Number(float64(t.Size())), true
	}
	return heap.Undefined, false
}

func MapIteratorStep(q Context, iterator *heap.Object, it *mapIterator) (heap.Value, bool) {
	if it.table == nil {
		return heap.Undefined, false
	}
	k, v, ok := it.table.Next(q.realm, &it.cursor)
	if !ok {
		it.Release()
		return heap.Undefined, false
	}
	switch it.kind {
	case IterateKeys:
		return k, true
	case IterateValues:
		return v, true
	}
	return heap.ObjectValue(creationContext(iterator).newArrayPair(k, v)), true
}

// MapIteratorPairStep is the pair step of the next method of Map Iterator objects.
func MapIteratorPairStep(state any) (heap.Value, heap.Value, PairStep) {
	it, _ := state.(*mapIterator)
	if it == nil || it.kind != IterateEntries {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if it.table == nil {
		return heap.Undefined, heap.Undefined, PairDone
	}
	k, v, ok, fast := it.table.NextDirect(&it.cursor)
	if !fast {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if !ok {
		it.Release()
		return heap.Undefined, heap.Undefined, PairDone
	}
	return k, v, PairYielded
}

func SetAddKernel(q Context, this, v heap.Value) (heap.Value, bool) {
	t := SetData(this)
	if t == nil || !t.Add(q.realm, v) {
		return heap.Undefined, false
	}
	return this, true
}

func SetDeleteKernel(q Context, this, v heap.Value) (heap.Value, bool) {
	if t := SetData(this); t != nil {
		return heap.Bool(t.Delete(q.realm, v)), true
	}
	return heap.Undefined, false
}

func SetHasKernel(q Context, this, v heap.Value) (heap.Value, bool) {
	if t := SetData(this); t != nil {
		return heap.Bool(t.Has(q.realm, v)), true
	}
	return heap.Undefined, false
}

func SetSizeKernel(q Context, this heap.Value) (heap.Value, bool) {
	if t := SetData(this); t != nil {
		return heap.Number(float64(t.Size())), true
	}
	return heap.Undefined, false
}

func SetIteratorStep(q Context, iterator *heap.Object, it *setIterator) (heap.Value, bool) {
	if it.table == nil {
		return heap.Undefined, false
	}
	k, _, ok := it.table.Next(q.realm, &it.cursor)
	if !ok {
		it.Release()
		return heap.Undefined, false
	}
	if it.kind == IterateEntries {
		return heap.ObjectValue(creationContext(iterator).newArrayPair(k, k)), true
	}
	return k, true
}

// SetIteratorPairStep is the pair step of the next method of Set Iterator objects.
func SetIteratorPairStep(state any) (heap.Value, heap.Value, PairStep) {
	it, _ := state.(*setIterator)
	if it == nil || it.kind != IterateEntries {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if it.table == nil {
		return heap.Undefined, heap.Undefined, PairDone
	}
	k, _, ok, fast := it.table.NextDirect(&it.cursor)
	if !fast {
		return heap.Undefined, heap.Undefined, PairDeclined
	}
	if !ok {
		it.Release()
		return heap.Undefined, heap.Undefined, PairDone
	}
	return k, k, PairYielded
}

// WeakMapData returns the [[WeakMapData]] of this, or nil when this is not a WeakMap object.
func WeakMapData(this heap.Value) *heap.WeakTable {
	if o := this.Object(); o != nil && heap.ObjectClass(o) == heap.ClassWeakMap {
		t, _ := heap.ObjectExtState(o).(*heap.WeakTable)
		return t
	}
	return nil
}

// WeakSetData returns the [[WeakSetData]] of this, or nil when this is not a WeakSet object.
func WeakSetData(this heap.Value) *heap.WeakTable {
	if o := this.Object(); o != nil && heap.ObjectClass(o) == heap.ClassWeakSet {
		t, _ := heap.ObjectExtState(o).(*heap.WeakTable)
		return t
	}
	return nil
}

func WeakMapDeleteKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := WeakMapData(this); t != nil {
		return heap.Bool(q.realm.CanBeHeldWeakly(k) && t.Delete(k)), true
	}
	return heap.Undefined, false
}

func WeakMapGetKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	t := WeakMapData(this)
	if t == nil {
		return heap.Undefined, false
	}
	if !q.realm.CanBeHeldWeakly(k) {
		return heap.Undefined, true
	}
	v, _ := t.Get(k)
	return v, true
}

func WeakMapHasKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := WeakMapData(this); t != nil {
		return heap.Bool(q.realm.CanBeHeldWeakly(k) && t.Has(k)), true
	}
	return heap.Undefined, false
}

func WeakMapSetKernel(q Context, this, k, v heap.Value) (heap.Value, bool) {
	if t := WeakMapData(this); t != nil && q.realm.CanBeHeldWeakly(k) {
		t.Set(k, v)
		return this, true
	}
	return heap.Undefined, false
}

func WeakSetAddKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := WeakSetData(this); t != nil && q.realm.CanBeHeldWeakly(k) {
		t.Set(k, heap.True)
		return this, true
	}
	return heap.Undefined, false
}

func WeakSetDeleteKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := WeakSetData(this); t != nil {
		return heap.Bool(q.realm.CanBeHeldWeakly(k) && t.Delete(k)), true
	}
	return heap.Undefined, false
}

func WeakSetHasKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if t := WeakSetData(this); t != nil {
		return heap.Bool(q.realm.CanBeHeldWeakly(k) && t.Has(k)), true
	}
	return heap.Undefined, false
}
