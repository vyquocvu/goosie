// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package engine

import (
	"fmt"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// This file checks the answers of the caches of property lookups against a lookup that uses no
// cache. The lookup decides by the classes of the objects and not by the shape families, which the
// caches rely on, and changes nothing that JavaScript can observe.

// cacheFailure describes a cache that answered with got where the lookup of key, which is nil when
// the cache is not about a single key, finds want. fp and pc are the instruction, or fp is nil for
// the instruction of the running frame.
func (ag *agent) cacheFailure(fp *heap.FuncProto, pc int, cache string, key *heap.Object, got, want string) string {
	if key != nil {
		cache += " of " + ag.DisplayString(heap.ObjectValue(key))
	}
	msg := heap.CacheMismatch(cache, got, want)
	if fp == nil {
		if len(ag.frames) == 0 {
			return "engine: " + msg
		}
		fr := &ag.frames[len(ag.frames)-1]
		// A frame that runs slow code continues after its instruction.
		fp, pc = fr.fp, max(fr.pc-1, 0)
	}
	return validationFailure(fp, pc, msg)
}

// checkReadHit checks that the property key of v is the data property at ref, or missing when ref
// is the slot for misses.
func (cx *ExecutionContext) checkReadHit(fp *heap.FuncProto, pc int, v heap.Value, key *heap.Object, ref *heap.Value) {
	p := heap.RealmPeek(cx.realmPart, v, key)
	switch p.Kind() {
	case peekData:
		if ref == p.Slot() && !heap.ValueIsPendingGlobal(*ref) && sameBits(*ref, *p.Slot()) {
			return
		}
	case peekMiss, peekNumericMiss:
		if ref == heap.ObjectRaw(heap.SpaceMissHolder(cx.space)).SlotRef(0) && sameBits(*ref, heap.Undefined) {
			return
		}
	}
	got := "the data property at " + fmt.Sprintf("%p", ref)
	if ref == heap.ObjectRaw(heap.SpaceMissHolder(cx.space)).SlotRef(0) {
		got = "a miss"
	}
	panic(cx.cacheFailure(fp, pc, "the read cache", key, got, p.String()))
}

// checkEntryRead checks the answer of e, an entry of the kind heap.CacheOwn or
// heap.CacheProto for the shape of o, where reading key from v starts at o.
func (cx *ExecutionContext) checkEntryRead(fp *heap.FuncProto, pc int, v heap.Value, o, key *heap.Object, e *heap.CacheEntry) {
	if e.Kind() == heap.CacheOwn {
		cx.checkReadHit(fp, pc, v, key, heap.ObjectRaw(o).SlotRef(int(e.Slot())))
		return
	}
	cx.checkReadHit(fp, pc, v, key, e.Ref())
}

// checkRememberedRead checks that the property key of v is the property q of holder.
func (cx *ExecutionContext) checkRememberedRead(v heap.Value, key, holder *heap.Object, q heap.Prop) {
	if p := heap.RealmPeek(cx.realmPart, v, key); p.Kind() != peekData && p.Kind() != peekAccessor || p.Holder() != holder || p.Prop() != q || heap.ValueIsPendingGlobal(*p.Slot()) {
		panic(cx.cacheFailure(nil, 0, "the cache of further shapes", key, fmt.Sprintf("the slot %d of the object %p", q.Slot(), holder), p.String()))
	}
}

// checkGetterHit checks that getter is the getter of the property key of v.
func (cx *ExecutionContext) checkGetterHit(fp *heap.FuncProto, pc int, v heap.Value, key, getter *heap.Object) {
	if p := heap.RealmPeek(cx.realmPart, v, key); p.Kind() != peekAccessor || heap.ValueAccessor(*p.Slot()).Getter() != getter {
		panic(cx.cacheFailure(fp, pc, "the getter cache", key, fmt.Sprintf("the getter %p", getter), p.String()))
	}
}

// checkOwnGetterHit checks that the property key of v is the accessor property in the slot of o.
func (cx *ExecutionContext) checkOwnGetterHit(fp *heap.FuncProto, pc int, v heap.Value, key *heap.Object, o *heap.Object, slot int32) {
	ref := heap.ObjectRaw(o).SlotRef(int(slot))
	if p := heap.RealmPeek(cx.realmPart, v, key); p.Kind() != peekAccessor || p.Slot() != ref {
		panic(cx.cacheFailure(fp, pc, "the own getter cache", key, fmt.Sprintf("the accessor property at %p", ref), p.String()))
	}
}

// checkLengthHit checks that n is the implicit length of v.
func (cx *ExecutionContext) checkLengthHit(fp *heap.FuncProto, pc int, v heap.Value, n float64) {
	if p := heap.RealmPeek(cx.realmPart, v, cx.Key(heap.KeyLength)); p.Kind() != peekLength || p.Length() != n {
		panic(cx.cacheFailure(fp, pc, "the implicit length", nil, fmt.Sprint(n), p.String()))
	}
}

// checkTypedArrayLengthHit checks that n is what the length of the typed array v is.
func (cx *ExecutionContext) checkTypedArrayLengthHit(fp *heap.FuncProto, pc int, v heap.Value, n float64) {
	getter := heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicTypedArrayPrototypeLengthGetter)
	cx.checkGetterHit(fp, pc, v, cx.Key(heap.KeyLength), getter)
	want := float64(heap.TypedArrayLength(heap.ValueRawObject(v)))
	t := heap.ObjectExtState(heap.ValueRawObject(v)).(*heap.TypedArray)
	if t.IsLengthTracking() && t.ArrayBuffer().IsShared() && t.ArrayBuffer().IsResizable() {
		if !(0 <= n && n <= want) {
			panic(cx.cacheFailure(fp, pc, "the typed array length cache", nil, fmt.Sprint(n), fmt.Sprint(want)))
		}
		return
	}
	if n != want {
		panic(cx.cacheFailure(fp, pc, "the typed array length cache", nil, fmt.Sprint(n), fmt.Sprint(want)))
	}
}

// checkStoreHit checks that a store to the property key of v goes to the own writable data
// property in the slot of o.
func (cx *ExecutionContext) checkStoreHit(fp *heap.FuncProto, pc int, v heap.Value, key *heap.Object, o *heap.Object, slot int32) {
	ref := heap.ObjectRaw(o).SlotRef(int(slot))
	p := heap.RealmPeek(cx.realmPart, v, key)
	if !v.IsObject() || p.Kind() != peekData || p.Holder() != heap.ValueRawObject(v) || p.Prop().Flags()&heap.FlagWritable == 0 || p.Slot() != ref {
		panic(cx.cacheFailure(fp, pc, "the store cache", key, fmt.Sprintf("the own data property at %p", ref), p.String()))
	}
}

// checkAddHit checks that a store to the property key of o adds it and gives o the shape next.
func (cx *ExecutionContext) checkAddHit(fp *heap.FuncProto, pc int, o, key *heap.Object, next *heap.Shape) {
	p := heap.RealmPeekFrom(cx.realmPart, o, key)
	inherited := p.Kind() == peekData && p.Holder() != o && p.Prop().Flags()&heap.FlagWritable != 0
	if p.Kind() != peekMiss && !inherited {
		panic(cx.cacheFailure(fp, pc, "the add cache", key, "a new property", p.String()))
	}
	cx.checkAddedShape(fp, pc, o, key, next)
}

// checkDefineHit checks that defining the data property key of o adds it and gives o the shape
// next.
func (cx *ExecutionContext) checkDefineHit(fp *heap.FuncProto, pc int, o, key *heap.Object, next *heap.Shape) {
	if p, why := heap.SpacePeekOwn(cx.space, o, key); why != "" {
		panic(cx.cacheFailure(fp, pc, "the define cache", key, "a new property", "an operation of "+why))
	} else if p.Kind() != peekMiss {
		panic(cx.cacheFailure(fp, pc, "the define cache", key, "a new property", p.String()))
	}
	cx.checkAddedShape(fp, pc, o, key, next)
}

// checkAddedShape checks that o can be given the new enumerable, writable and configurable data
// property key by moving it to the shape next.
func (cx *ExecutionContext) checkAddedShape(fp *heap.FuncProto, pc int, o, key *heap.Object, next *heap.Shape) {
	s := heap.ObjectShape(o)
	var want string
	switch {
	case !heap.ObjectIsExtensible(o):
		want = "an object that is not extensible"
	case heap.ObjectIsProto(o):
		want = "a prototype"
	case s.Private():
		want = "an object with a private shape"
	case heap.ObjectSlotCount(o) != int(s.Count()):
		want = fmt.Sprintf("%d slots for %d properties", heap.ObjectSlotCount(o), s.Count())
	case !s.IsAddedDataShape(key, next):
		want = "another shape"
	default:
		return
	}
	panic(cx.cacheFailure(fp, pc, "the cache of the next shape", key, "a new property", want))
}

// checkSetterHit checks that setter is the setter of the property key of v.
func (cx *ExecutionContext) checkSetterHit(fp *heap.FuncProto, pc int, v heap.Value, key, setter *heap.Object) {
	if p := heap.RealmPeek(cx.realmPart, v, key); !v.IsObject() || p.Kind() != peekAccessor || heap.ValueAccessor(*p.Slot()).Setter() != setter {
		panic(cx.cacheFailure(fp, pc, "the setter cache", key, fmt.Sprintf("the setter %p", setter), p.String()))
	}
}

// checkGlobalExists checks that the global variable key exists, as c says.
func (cx *ExecutionContext) checkGlobalExists(fp *heap.FuncProto, pc int, key *heap.Object, c *heap.GlobalCache) {
	if p := cx.peekGlobal(key); c.Holder() != heap.RealmGlobal(cx.realmPart) || p.Kind() != peekData && p.Kind() != peekAccessor {
		panic(cx.cacheFailure(fp, pc, "the cache of existing globals", key, fmt.Sprintf("a binding of the global object %p", c.Holder()), p.String()))
	}
}

// checkGlobalHit checks that the global variable key is where c says, and that it can be assigned
// if write is set.
func (cx *ExecutionContext) checkGlobalHit(fp *heap.FuncProto, pc int, key *heap.Object, c *heap.GlobalCache, write bool) {
	p := cx.peekGlobal(key)
	if c.Holder() != heap.RealmGlobal(cx.realmPart) || p.Kind() != peekData || p.Slot() != c.Ref() || heap.ValueRawObject(*c.Ref()) == tdzObject || heap.ValueIsPendingGlobal(*c.Ref()) || write && p.Prop().Flags()&heap.FlagWritable == 0 {
		panic(cx.cacheFailure(fp, pc, "the global cache", key, fmt.Sprintf("the initialized binding at %p of the global object %p", c.Ref(), c.Holder()), p.String()))
	}
}

// peekGlobal looks the global variable key up in the lexical declarations and then in the own
// properties of the global object.
func (cx *ExecutionContext) peekGlobal(key *heap.Object) heap.Peeked {
	gl := heap.RealmGlobalLex(cx.realmPart)
	if q, ok := heap.ObjectShape(gl).Lookup(key); ok {
		return heap.NewPeekedData(gl, q)
	}
	g := heap.RealmGlobal(cx.realmPart)
	p, why := heap.SpacePeekOwn(cx.space, g, key)
	if why != "" {
		return heap.NewPeekedOpaque(g, why)
	}
	return p
}

// checkInstanceofHit checks that r is the result of v instanceof Value{O: c}, whose prototype
// property is in the slot.
func (cx *ExecutionContext) checkInstanceofHit(fp *heap.FuncProto, pc int, v heap.Value, c *heap.Object, slot int32, r bool) {
	ref := heap.ObjectRaw(c).SlotRef(int(slot))
	key := cx.WellKnownSymbol(heap.SymbolHasInstance)
	hasInstance := heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicFunctionPrototypeHasInstance)
	if p := heap.RealmPeekFrom(cx.realmPart, c, key); p.Kind() != peekData || heap.ValueRawObject(*p.Slot()) != hasInstance {
		panic(cx.cacheFailure(fp, pc, "the instanceof cache", key, fmt.Sprintf("the function %p", hasInstance), p.String()))
	}
	if heap.ObjectFn(c) == nil || heap.ObjectFn(c).Bound() != nil {
		panic(cx.cacheFailure(fp, pc, "the instanceof cache", nil, "an ordinary function", "another object"))
	}
	cx.checkReadHit(fp, pc, heap.RawObjectValue(c), cx.Key(heap.KeyPrototype), ref)
	want := false
	if v.IsObject() && heap.ObjectClass(heap.ValueRawObject(v)) != heap.ClassProxy {
		for h := heap.ObjectShape(heap.ValueRawObject(v)).Proto(); h != nil && !want; h = heap.ObjectShape(h).Proto() {
			want = h == heap.ValueRawObject(*ref)
			if heap.ObjectClass(h) == heap.ClassProxy && !want {
				panic(cx.cacheFailure(fp, pc, "the instanceof cache", nil, fmt.Sprint(r), "a proxy on the prototype chain"))
			}
		}
	}
	if v.IsObject() && heap.ObjectClass(heap.ValueRawObject(v)) == heap.ClassProxy || r != want {
		panic(cx.cacheFailure(fp, pc, "the instanceof cache", nil, fmt.Sprint(r), "another result"))
	}
}

// checkInstanceShape checks that s is the shape of a new instance in the realm r whose prototype
// is proto.
func (cx *ExecutionContext) checkInstanceShape(fp *heap.FuncProto, pc int, proto *heap.Object, r *heap.RealmPart, s *heap.Shape) {
	if !s.IsEmptyOrdinaryRoot(proto, r, cx.space) {
		panic(cx.cacheFailure(fp, pc, "the cache of the instance shape", nil, fmt.Sprintf("a shape for the prototype %p", s.Proto()), fmt.Sprintf("the prototype %p", proto)))
	}
}

// checkReturnedProperty checks the answer of e, the entry of the property that c returns of this.
func (cx *ExecutionContext) checkReturnedProperty(c *heap.FuncProto, this heap.Value, e *heap.CacheEntry) {
	get := c.Code()[1]
	if get.Op != bytecode.OpGetProp {
		panic(validationFailure(c, 1, "the property that the function returns is not read here"))
	}
	cx.contextOf(c.Realm()).checkEntryRead(c, 1, this, heap.ValueRawObject(this), c.Keys()[get.C], e)
}

func (cx *ExecutionContext) checkLeafBasic(c *heap.FuncProto, f *heap.Object) {
	if !c.InlineFrames() || c.IsGenerator() || c.IsAsync() || heap.ObjectFn(f) == nil || heap.ObjectFn(f).IsClassConstructor() || c.Realm() != cx.realmPart {
		panic(validationFailure(c, 0, "leaf shortcut called on ineligible function"))
	}
}

func (cx *ExecutionContext) checkLeafParamProp(c *heap.FuncProto, f *heap.Object, pv heap.Value, po *heap.Object, e *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	get := c.Code()[0]
	if get.Op != bytecode.OpGetProp {
		panic(validationFailure(c, 0, "leaf param prop does not start with OpGetProp"))
	}
	cx.contextOf(c.Realm()).checkEntryRead(c, 0, pv, po, c.Keys()[get.C], e)
}

func (cx *ExecutionContext) checkLeafParamInstanceof(c *heap.FuncProto, f *heap.Object, arg heap.Value, co *heap.Object, r bool) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkGlobalHit(c, 0, c.Keys()[c.Code()[0].B], c.Leaf().Global(), false)
	rcx.checkInstanceofHit(c, 1, arg, co, c.Leaf().Cache().Slot(), r)
}

func (cx *ExecutionContext) checkLeafThisPropLength(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e *heap.CacheEntry, ao *heap.Object) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e)
	rcx.checkLengthHit(c, 2, heap.RawObjectValue(ao), float64(heap.ObjectLength(ao)))
}

func (cx *ExecutionContext) checkLeafThisPropIndex(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	cx.contextOf(c.Realm()).checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e)
}

func (cx *ExecutionContext) checkLeafThisPropSetGlobal(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkGlobalHit(c, 1, c.Keys()[c.Code()[1].B], c.Leaf().Global(), false)
	rcx.checkStoreHit(c, 2, tv, c.Keys()[c.Code()[2].B], to, e.Slot())
}

func (cx *ExecutionContext) checkLeafThisPropBitGlobal(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e, e2 *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e)
	rcx.checkGlobalHit(c, 2, c.Keys()[c.Code()[2].B], c.Leaf().Global(), false)
	rcx.checkStoreHit(c, 4, tv, c.Keys()[c.Code()[4].B], to, e2.Slot())
}

func (cx *ExecutionContext) checkLeafThisPropSetConst(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	cx.contextOf(c.Realm()).checkStoreHit(c, 2, tv, c.Keys()[c.Code()[2].B], to, e.Slot())
}

func (cx *ExecutionContext) checkLeafThisPropBitOrEqGlobal(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e)
	rcx.checkGlobalHit(c, 2, c.Keys()[c.Code()[2].B], c.Leaf().Global(), false)
	rcx.checkGlobalHit(c, 8, c.Keys()[c.Code()[8].B], c.Leaf().Global2(), false)
}

func (cx *ExecutionContext) checkLeafThisPropCmpGlobalProp(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e1 *heap.CacheEntry, gv heap.Value, goObj *heap.Object, e2 *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e1)
	rcx.checkGlobalHit(c, 2, c.Keys()[c.Code()[2].B], c.Leaf().Global(), false)
	rcx.checkEntryRead(c, 3, gv, goObj, c.Keys()[c.Code()[3].C], e2)
}

func (cx *ExecutionContext) checkLeafThisPropSelect(c *heap.FuncProto, f *heap.Object, tv heap.Value, to *heap.Object, e1 *heap.CacheEntry, gv heap.Value, goObj *heap.Object, e2 *heap.CacheEntry, eq bool, e3 *heap.CacheEntry) {
	cx.checkLeafBasic(c, f)
	rcx := cx.contextOf(c.Realm())
	rcx.checkEntryRead(c, 1, tv, to, c.Keys()[c.Code()[1].C], e1)
	rcx.checkGlobalHit(c, 2, c.Keys()[c.Code()[2].B], c.Leaf().Global(), false)
	rcx.checkEntryRead(c, 3, gv, goObj, c.Keys()[c.Code()[3].C], e2)
	selPC := 7
	if eq {
		selPC = 5
	}
	rcx.checkEntryRead(c, selPC, tv, to, c.Keys()[c.Code()[selPC].C], e3)
}

// checkSimpleCtorInstance validates that constructing inst via the SimpleCtor shortcut on fnCode
// matches creating an empty ordinary instance with root/proto and assigning each field in order.
func (cx *ExecutionContext) checkSimpleCtorInstance(fp *heap.FuncProto, pc int, fnCode *heap.FuncProto, f *heap.Object, root *heap.Shape, proto *heap.Object, finalShape *heap.Shape, inst *heap.Object) {
	if heap.ObjectFn(f) == nil || heap.ObjectFn(f).HasFields() {
		panic(validationFailure(fp, pc, "SimpleCtor shortcut used on constructor with class fields"))
	}
	cx.checkInstanceShape(fp, pc, proto, fnCode.Realm(), root)
	sc := fnCode.SimpleCtor()
	if sc == nil {
		panic(validationFailure(fp, pc, "SimpleCtor shortcut used without SimpleCtor metadata"))
	}
	s := root
	for i := range sc.FieldCount() {
		k := sc.FieldKey(i)
		p := heap.RealmPeekFrom(cx.realmPart, proto, k)
		inherited := p.Kind() == peekData && p.Prop().Flags()&heap.FlagWritable != 0
		if p.Kind() != peekMiss && !inherited {
			panic(cx.cacheFailure(fp, pc, "the SimpleCtor prototype check", k, "writable or absent on prototype", p.String()))
		}
		next := s.With(k, heap.FlagsData)
		if next.Private() || !s.IsAddedDataShape(k, next) {
			panic(cx.cacheFailure(fp, pc, "the SimpleCtor shape chain", k, "added data shape", "mismatch"))
		}
		s = next
	}
	if s != finalShape || heap.ObjectShape(inst) != finalShape {
		panic(validationFailure(fp, pc, "SimpleCtor final shape mismatch"))
	}
	if heap.ObjectSlotCount(inst) != sc.FieldCount() {
		panic(validationFailure(fp, pc, fmt.Sprintf("SimpleCtor instance has %d slots, want %d", heap.ObjectSlotCount(inst), sc.FieldCount())))
	}
}

// checkForwardCtor validates the prototype method and Function.prototype.apply resolution of fc,
// and when inst is non-nil validates the constructed SimpleCtor instance.
func (cx *ExecutionContext) checkForwardCtor(fp *heap.FuncProto, pc int, fnCode *heap.FuncProto, root *heap.Shape, proto, applyFn, target *heap.Object, finalShape *heap.Shape, inst *heap.Object) {
	fc := fnCode.ForwardCtor()
	if fc == nil {
		panic(validationFailure(fp, pc, "ForwardCtor shortcut used without ForwardCtor metadata"))
	}
	cx.checkInstanceShape(fp, pc, proto, fnCode.Realm(), root)
	if pm := heap.RealmPeekFrom(cx.realmPart, proto, fc.MethodKey()); pm.Kind() != peekData || heap.ValueRawObject(*pm.Slot()) != target {
		panic(cx.cacheFailure(fp, pc, "the ForwardCtor method cache", fc.MethodKey(), fmt.Sprintf("target %p", target), pm.String()))
	}
	if pa := heap.RealmPeekFrom(cx.realmPart, target, fc.ApplyKey()); pa.Kind() != peekData || heap.ValueRawObject(*pa.Slot()) != applyFn {
		panic(cx.cacheFailure(fp, pc, "the ForwardCtor apply cache", fc.ApplyKey(), fmt.Sprintf("apply %p", applyFn), pa.String()))
	}
	if inst != nil {
		cx.checkSimpleCtorInstance(fp, pc, heap.ObjectFn(target).Code(), target, root, proto, finalShape, inst)
	}
}

// checkSimpleNewWrapper validates the global lookup, constructor prototype lookup, instance root
// shape, and SimpleCtor instance construction performed by the SimpleNewWrapper shortcut.
func (cx *ExecutionContext) checkSimpleNewWrapper(c *heap.FuncProto, ctor, proto *heap.Object, fnCode *heap.FuncProto, root, finalShape *heap.Shape, inst *heap.Object) {
	nw := c.SimpleNewWrapper()
	if nw == nil {
		panic(validationFailure(c, 0, "SimpleNewWrapper shortcut used without metadata"))
	}
	rcx := cx.contextOf(c.Realm())
	rcx.checkGlobalHit(c, 0, c.Keys()[c.Code()[0].B], nw.Global(), false)
	newPC := 1 + len(nw.Params())
	rcx.checkReadHit(c, newPC, heap.RawObjectValue(ctor), cx.Key(heap.KeyPrototype), heap.ObjectRaw(ctor).SlotRef(int(nw.Site().Slot())))
	rcx.checkSimpleCtorInstance(c, newPC, fnCode, ctor, root, proto, finalShape, inst)
}

const peekAccessor = heap.PeekAccessor

const peekData = heap.PeekData

const peekLength = heap.PeekLength

const peekMiss = heap.PeekMiss

const peekNumericMiss = heap.PeekNumericMiss

const peekOpaque = heap.PeekOpaque
