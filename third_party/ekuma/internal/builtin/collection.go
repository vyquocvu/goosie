// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/collection"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func thisMap(cx *engine.ExecutionContext, this value.Value, name string) *collection.Table {
	t := quiet.MapData(this)
	if t == nil {
		cx.ThrowTypeError("Map.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return t
}

func thisSet(cx *engine.ExecutionContext, this value.Value, name string) *collection.Table {
	t := quiet.SetData(this)
	if t == nil {
		cx.ThrowTypeError("Set.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return t
}

// addEntriesFromIterable implements AddEntriesFromIterable. When fast is not nil, it is
// called instead of adder, which must then be the original set method of the collection.
func addEntriesFromIterable(cx *engine.ExecutionContext, target *value.Object, iterable value.Value, adder *value.Object, fast func(k, v value.Value)) {
	cx.Iterate(iterable, func(e value.Value) bool {
		if !e.IsObject() {
			cx.ThrowTypeError("iterator value " + cx.DisplayString(e) + " is not an entry object")
		}
		eo := e.Object()
		k, ok := value.Element(eo, 0)
		if !ok {
			k = cx.Index(e, 0)
		}
		v, ok := value.Element(eo, 1)
		if !ok {
			v = cx.Index(e, 1)
		}
		if fast != nil {
			fast(k, v)
		} else {
			cx.Call(adder, value.ObjectValue(target), k, v)
		}
		return true
	})
}

// reserveProbe is the number of distinct initial keys that justify reserving more space.
const reserveProbe = 16

// An array's iterator may stop early or yield repeated keys, regardless of its length.
const maxReserve = 1 << 16

func reserveAfter(cx *engine.ExecutionContext, t *collection.Table, i, n int) {
	if i == reserveProbe && t.Size() == reserveProbe && n >= 2*reserveProbe {
		checkCollectionSize(cx, t.Reserve(cx, min(n, maxReserve, collection.MaxEntries())))
	}
}

func checkCollectionSize(cx *engine.ExecutionContext, ok bool) {
	if !ok {
		cx.ThrowRangeError("too many entries in Map or Set")
	}
}

// adderOf returns the method name of the new collection o, or throws a TypeError.
func adderOf(cx *engine.ExecutionContext, o *value.Object, name *value.Object) *value.Object {
	adder := cx.Get(o, value.NamedKey(name))
	if !adder.IsCallable() {
		cx.ThrowTypeError("the " + wtf8.DisplayUTF8(name.String()) + " method of the new collection is not a function")
	}
	return adder.Object()
}

// speciesGetter defines the getter of Symbol.species that returns this on the constructor c.
func speciesGetter(cx *engine.ExecutionContext, c *value.Object) {
	getter(cx, c, cx.WellKnownSymbol(value.SymbolSpecies), "[Symbol.species]", nativeReturnThis)
}

// nativeReturnThis is the getters and methods that return their this value.
var nativeReturnThis = engine.RegisterNative(returnThis)

func returnThis(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return this
}

// groupBy implements GroupBy. It calls add with every value and the result of the callback for it.
func groupBy(cx *engine.ExecutionContext, items, cb value.Value, add func(k, v value.Value)) {
	cx.RequireObjectCoercible(items, "groupBy")
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	k := 0.0
	cx.Iterate(items, func(v value.Value) bool {
		key := cx.Call(cb.Object(), value.Undefined, v, value.Number(k))
		add(key, v)
		k++
		return true
	})
}

// appendToGroup adds v at the end of the array g of a group, which no code has seen yet.
func appendToGroup(cx *engine.ExecutionContext, g *value.Object, v value.Value) {
	if _, ok := cx.Quiet().AppendElement(g, v); ok {
		return
	}
	cx.CreateDataPropertyOrThrow(g, bigKey(cx, cx.LengthOfArrayLike(g)), v)
}

// The kernels of the methods are the methods for a Map object.
var (
	nativeMapConstructor = engine.RegisterNative(mapConstructor)
	nativeMapGroupBy     = engine.RegisterNative(mapGroupBy)
	nativeMapClear       = engine.RegisterNative(mapClear)
	nativeMapDelete      = engine.RegisterNativeWithKernels(mapDelete, engine.Kernels{
		Method1:  quiet.MapDeleteKernel,
		Contract: polledContract,
	})
	nativeMapGet = engine.RegisterNativeWithKernels(mapGet, engine.Kernels{
		Method1:  quiet.MapGetKernel,
		Contract: polledContract,
	})
	nativeMapHas = engine.RegisterNativeWithKernels(mapHas, engine.Kernels{
		Method1:  quiet.MapHasKernel,
		Contract: polledContract,
	})
	nativeMapSet = engine.RegisterNativeWithKernels(mapSet, engine.Kernels{
		Method2:  quiet.MapSetKernel,
		Contract: polledContract,
	})
	nativeMapGetOrInsert         = engine.RegisterNative(mapGetOrInsert)
	nativeMapGetOrInsertComputed = engine.RegisterNative(mapGetOrInsertComputed)
	nativeMapForEach             = engine.RegisterNative(mapForEach)
	nativeMapSize                = engine.RegisterNativeWithKernels(mapSize, engine.Kernels{
		Method0:  quiet.MapSizeKernel,
		Contract: shortContract,
	})
	nativeMapKeys         = engine.RegisterNative(mapIterationNative("keys", quiet.IterateKeys))
	nativeMapValues       = engine.RegisterNative(mapIterationNative("values", quiet.IterateValues))
	nativeMapEntries      = engine.RegisterNative(mapIterationNative("entries", quiet.IterateEntries))
	nativeMapIteratorNext = engine.RegisterPlainIteratorNext(engine.IteratorClosureRealm, "next method called on an object that is not a Map Iterator", quiet.MapIteratorStep, quiet.MapIteratorPairStep)
)

func initMap(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicMapPrototype, proto)
	ctor := lazyConstructor(cx, "Map", 0, value.IntrinsicMapPrototype, nativeMapConstructor)
	speciesGetter(cx, ctor)
	method(cx, ctor, "groupBy", 2, nativeMapGroupBy)

	method(cx, proto, "clear", 0, nativeMapClear)
	method(cx, proto, "delete", 1, nativeMapDelete)
	method(cx, proto, "get", 1, nativeMapGet)
	method(cx, proto, "has", 1, nativeMapHas)
	set := method(cx, proto, "set", 2, nativeMapSet)
	cx.SetIntrinsic(value.IntrinsicMapPrototypeSet, set)
	method(cx, proto, "getOrInsert", 2, nativeMapGetOrInsert)
	method(cx, proto, "getOrInsertComputed", 2, nativeMapGetOrInsertComputed)
	method(cx, proto, "forEach", 1, nativeMapForEach)
	getter(cx, proto, cx.Key(value.KeySize), "size", nativeMapSize)

	iterProto := cx.NewObject(cx.Intrinsic(value.IntrinsicIteratorPrototype))
	cx.SetIntrinsic(value.IntrinsicMapIteratorPrototype, iterProto)
	method(cx, proto, "keys", 0, nativeMapKeys)
	method(cx, proto, "values", 0, nativeMapValues)
	entries := method(cx, proto, "entries", 0, nativeMapEntries)
	cx.SetIntrinsic(value.IntrinsicMapPrototypeEntries, entries)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolIterator), value.ObjectValue(entries), value.FlagsHidden)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Map"), value.FlagConfigurable)

	next := method(cx, iterProto, "next", 0, nativeMapIteratorNext)
	cx.SetIntrinsic(value.IntrinsicMapIteratorPrototypeNext, next)
	cx.Define(iterProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Map Iterator"), value.FlagConfigurable)
}

func mapConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor Map requires 'new'")
	}
	targetProto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicMapPrototype)
	iterable := arg(args, 0)
	if iterable.IsObject() {
		if m, ok := quiet.NewMapCopy(cx.Quiet(), targetProto, iterable); ok {
			return value.ObjectValue(m)
		}
	}
	t := &collection.Table{}
	m := cx.Quiet().NewMapObject(targetProto, t)
	if iterable.IsNullish() {
		return value.ObjectValue(m)
	}
	adder := adderOf(cx, m, cx.Key(value.KeySet))
	var fast func(k, v value.Value)
	if adder == cx.Intrinsic(value.IntrinsicMapPrototypeSet) {
		n := value.ElementCount(iterable)
		var i int
		fast = func(k, v value.Value) {
			checkCollectionSize(cx, t.Set(cx, k, v))
			i++
			reserveAfter(cx, t, i, n)
		}
	}
	addEntriesFromIterable(cx, m, iterable, adder, fast)
	if fast != nil {
		t.Trim(cx)
	}
	return value.ObjectValue(m)
}

func mapGroupBy(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := &collection.Table{}
	groupBy(cx, arg(args, 0), arg(args, 1), func(k, v value.Value) {
		g, ok := t.Get(cx, k)
		if !ok {
			g = value.ObjectValue(cx.NewEmptyArrayWithRoom(value.MinElems))
			checkCollectionSize(cx, t.Append(cx, k, g))
		}
		appendToGroup(cx, g.Object(), v)
	})
	return value.ObjectValue(cx.Quiet().NewMapObject(cx.Intrinsic(value.IntrinsicMapPrototype), t))
}

func mapClear(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	thisMap(cx, this, "clear").Clear()
	return value.Undefined
}

func mapDelete(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(thisMap(cx, this, "delete").Delete(cx, arg(args, 0)))
}

func mapGet(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v, _ := thisMap(cx, this, "get").Get(cx, arg(args, 0))
	return v
}

func mapHas(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(thisMap(cx, this, "has").Has(cx, arg(args, 0)))
}

func mapSet(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	checkCollectionSize(cx, thisMap(cx, this, "set").Set(cx, arg(args, 0), arg(args, 1)))
	return this
}

func mapGetOrInsert(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisMap(cx, this, "getOrInsert")
	k, v := arg(args, 0), arg(args, 1)
	if old, ok := t.Get(cx, k); ok {
		return old
	}
	checkCollectionSize(cx, t.Append(cx, k, v))
	return v
}

func mapGetOrInsertComputed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisMap(cx, this, "getOrInsertComputed")
	k, cb := arg(args, 0), arg(args, 1)
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	if k.IsNumber() && k.Number() == 0 {
		k = value.Number(0)
	}
	if old, ok := t.Get(cx, k); ok {
		return old
	}
	v := cx.Call(cb.Object(), value.Undefined, k)
	checkCollectionSize(cx, t.Set(cx, k, v))
	return v
}

func mapForEach(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisMap(cx, this, "forEach")
	cb := arg(args, 0)
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	thisArg := arg(args, 1)
	// The callee does not keep its arguments, so one slice serves every call.
	argv := []value.Value{value.Undefined, value.Undefined, this}
	c := t.Start()
	for {
		k, v, ok := t.Next(cx, &c)
		if !ok {
			return value.Undefined
		}
		argv[0], argv[1], argv[2] = v, k, this
		cx.Call(cb.Object(), thisArg, argv...)
	}
}

func mapSize(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(float64(thisMap(cx, this, "size").Size()))
}

// mapIterationNative returns the method name of Map.prototype, which returns a Map Iterator of kind.
//
//go:noinline
func mapIterationNative(name string, kind quiet.IterationKind) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		t := thisMap(cx, this, name)
		return value.ObjectValue(cx.NewIteratorObject(cx.Intrinsic(value.IntrinsicMapIteratorPrototype), quiet.NewMapIterator(t, kind)))
	}
}

// setRecord is a Set Record.
type setRecord struct {
	obj  *value.Object
	size float64
	has  *value.Object
	keys *value.Object

	// table is the [[SetData]] of obj when obj is a Set and has is %Set.prototype.has%,
	// so that a lookup in table gives the result of calling has.
	table *collection.Table

	// pace counts the lookups in table, which run no JavaScript, between checks for an
	// interruption.
	pace poll.Pacer
}

// getSetRecord implements GetSetRecord.
func getSetRecord(cx *engine.ExecutionContext, v value.Value) setRecord {
	if !v.IsObject() {
		cx.ThrowTypeError(cx.DisplayString(v) + " is not an object")
	}
	o := v.Object()
	n := cx.ToNumber(cx.Get(o, value.NamedKey(cx.Key(value.KeySize))))
	if n != n {
		cx.ThrowTypeError("the size of a set-like object must be a number")
	}
	size := cx.ToIntegerOrInfinity(value.Number(n))
	if size < 0 {
		cx.ThrowRangeError("the size of a set-like object must not be negative")
	}
	has := cx.Get(o, value.NamedKey(cx.Key(value.KeyHas)))
	if !has.IsCallable() {
		cx.ThrowTypeError("the has method of a set-like object must be a function")
	}
	keys := cx.Get(o, value.NamedKey(cx.Key(value.KeyKeys)))
	if !keys.IsCallable() {
		cx.ThrowTypeError("the keys method of a set-like object must be a function")
	}
	r := setRecord{
		obj:  o,
		size: size,
		has:  has.Object(),
		keys: keys.Object(),
	}
	if r.has == cx.Intrinsic(value.IntrinsicSetPrototypeHas) {
		r.table = quiet.SetData(v)
	}
	return r
}

// otherHas returns ToBoolean(Call(r.[[Has]], r.[[SetObject]], « e »)).
func (r *setRecord) otherHas(cx *engine.ExecutionContext, e value.Value) bool {
	if r.table != nil {
		r.pace.Step(cx)
		return r.table.Has(cx, e)
	}
	return value.ToBoolean(cx.Call(r.has, value.ObjectValue(r.obj), e))
}

// keysIterator implements GetKeysIterator(r) and returns the iterator and its next method.
func (r *setRecord) keysIterator(cx *engine.ExecutionContext) (it, next value.Value) {
	it = cx.Call(r.keys, value.ObjectValue(r.obj))
	if !it.IsObject() {
		cx.ThrowTypeError("the keys method of a set-like object must return an object")
	}
	next = cx.GetV(it, cx.Key(value.KeyNext))
	if !next.IsCallable() {
		cx.ThrowTypeError("the iterator of a set-like object must have a next method")
	}
	return it, next
}

// eachKey iterates the iterator that GetKeysIterator returns for r.
// When f returns false, the iteration stops and the iterator is closed.
func (r *setRecord) eachKey(cx *engine.ExecutionContext, f func(value.Value) bool) {
	it, next := r.keysIterator(cx)
	cx.IterateRecord(it, next, f)
}

func newSet(cx *engine.ExecutionContext, t *collection.Table) value.Value {
	return value.ObjectValue(cx.Quiet().NewSetObject(cx.Intrinsic(value.IntrinsicSetPrototype), t))
}

// The kernels of the methods are the methods for a Set object.
var (
	nativeSetConstructor = engine.RegisterNative(setConstructor)
	nativeSetAdd         = engine.RegisterNativeWithKernels(setAdd, engine.Kernels{
		Method1:  quiet.SetAddKernel,
		Contract: polledContract,
	})
	nativeSetClear  = engine.RegisterNative(setClear)
	nativeSetDelete = engine.RegisterNativeWithKernels(setDelete, engine.Kernels{
		Method1:  quiet.SetDeleteKernel,
		Contract: polledContract,
	})
	nativeSetHas = engine.RegisterNativeWithKernels(setHas, engine.Kernels{
		Method1:  quiet.SetHasKernel,
		Contract: polledContract,
	})
	nativeSetForEach = engine.RegisterNative(setForEach)
	nativeSetSize    = engine.RegisterNativeWithKernels(setSize, engine.Kernels{
		Method0:  quiet.SetSizeKernel,
		Contract: shortContract,
	})
	nativeSetUnion               = engine.RegisterNative(setUnion)
	nativeSetIntersection        = engine.RegisterNative(setIntersection)
	nativeSetDifference          = engine.RegisterNative(setDifference)
	nativeSetSymmetricDifference = engine.RegisterNative(setSymmetricDifference)
	nativeSetIsSubsetOf          = engine.RegisterNative(setIsSubsetOf)
	nativeSetIsSupersetOf        = engine.RegisterNative(setIsSupersetOf)
	nativeSetIsDisjointFrom      = engine.RegisterNative(setIsDisjointFrom)
	nativeSetEntries             = engine.RegisterNative(setIterationNative("entries", quiet.IterateEntries))
	nativeSetValues              = engine.RegisterNative(setIterationNative("values", quiet.IterateValues))
	nativeSetIteratorNext        = engine.RegisterPlainIteratorNext(engine.IteratorClosureRealm, "next method called on an object that is not a Set Iterator", quiet.SetIteratorStep, quiet.SetIteratorPairStep)
)

func initSet(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicSetPrototype, proto)
	ctor := lazyConstructor(cx, "Set", 0, value.IntrinsicSetPrototype, nativeSetConstructor)
	speciesGetter(cx, ctor)

	add := method(cx, proto, "add", 1, nativeSetAdd)
	cx.SetIntrinsic(value.IntrinsicSetPrototypeAdd, add)
	method(cx, proto, "clear", 0, nativeSetClear)
	method(cx, proto, "delete", 1, nativeSetDelete)
	has := method(cx, proto, "has", 1, nativeSetHas)
	cx.SetIntrinsic(value.IntrinsicSetPrototypeHas, has)
	method(cx, proto, "forEach", 1, nativeSetForEach)
	getter(cx, proto, cx.Key(value.KeySize), "size", nativeSetSize)

	method(cx, proto, "union", 1, nativeSetUnion)
	method(cx, proto, "intersection", 1, nativeSetIntersection)
	method(cx, proto, "difference", 1, nativeSetDifference)
	method(cx, proto, "symmetricDifference", 1, nativeSetSymmetricDifference)
	method(cx, proto, "isSubsetOf", 1, nativeSetIsSubsetOf)
	method(cx, proto, "isSupersetOf", 1, nativeSetIsSupersetOf)
	method(cx, proto, "isDisjointFrom", 1, nativeSetIsDisjointFrom)

	iterProto := cx.NewObject(cx.Intrinsic(value.IntrinsicIteratorPrototype))
	cx.SetIntrinsic(value.IntrinsicSetIteratorPrototype, iterProto)
	method(cx, proto, "entries", 0, nativeSetEntries)
	values := method(cx, proto, "values", 0, nativeSetValues)
	cx.SetIntrinsic(value.IntrinsicSetPrototypeValues, values)
	cx.Define(proto, cx.Key(value.KeyKeys), value.ObjectValue(values), value.FlagsHidden)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolIterator), value.ObjectValue(values), value.FlagsHidden)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Set"), value.FlagConfigurable)

	next := method(cx, iterProto, "next", 0, nativeSetIteratorNext)
	cx.SetIntrinsic(value.IntrinsicSetIteratorPrototypeNext, next)
	cx.Define(iterProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Set Iterator"), value.FlagConfigurable)
}

func setConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor Set requires 'new'")
	}
	targetProto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicSetPrototype)
	iterable := arg(args, 0)
	if iterable.IsObject() {
		if s, ok := quiet.NewSetCopy(cx.Quiet(), targetProto, iterable); ok {
			return value.ObjectValue(s)
		}
	}
	t := &collection.Table{}
	s := cx.Quiet().NewSetObject(targetProto, t)
	if iterable.IsNullish() {
		return value.ObjectValue(s)
	}
	adder := adderOf(cx, s, cx.Key(value.KeyAdd))
	if adder == cx.Intrinsic(value.IntrinsicSetPrototypeAdd) {
		n := value.ElementCount(iterable)
		var i int
		cx.Iterate(iterable, func(e value.Value) bool {
			checkCollectionSize(cx, t.Add(cx, e))
			i++
			reserveAfter(cx, t, i, n)
			return true
		})
		t.Trim(cx)
		return value.ObjectValue(s)
	}
	cx.Iterate(iterable, func(e value.Value) bool {
		cx.Call(adder, value.ObjectValue(s), e)
		return true
	})
	return value.ObjectValue(s)
}

func setAdd(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	checkCollectionSize(cx, thisSet(cx, this, "add").Add(cx, arg(args, 0)))
	return this
}

func setClear(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	thisSet(cx, this, "clear").Clear()
	return value.Undefined
}

func setDelete(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(thisSet(cx, this, "delete").Delete(cx, arg(args, 0)))
}

func setHas(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(thisSet(cx, this, "has").Has(cx, arg(args, 0)))
}

func setForEach(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "forEach")
	cb := arg(args, 0)
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	thisArg := arg(args, 1)
	argv := []value.Value{value.Undefined, value.Undefined, this}
	c := t.Start()
	for {
		k, _, ok := t.Next(cx, &c)
		if !ok {
			return value.Undefined
		}
		argv[0], argv[1], argv[2] = k, k, this
		cx.Call(cb.Object(), thisArg, argv...)
	}
}

func setSize(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(float64(thisSet(cx, this, "size").Size()))
}

func setUnion(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "union")
	r := getSetRecord(cx, arg(args, 0))
	it, next := r.keysIterator(cx)
	result := t.Clone(cx)
	cx.IterateRecord(it, next, func(e value.Value) bool {
		checkCollectionSize(cx, result.Add(cx, e))
		return true
	})
	return newSet(cx, result)
}

func setIntersection(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "intersection")
	r := getSetRecord(cx, arg(args, 0))
	result := &collection.Table{}
	if float64(t.Size()) <= r.size {
		c := t.Start()
		for {
			e, _, ok := t.Next(cx, &c)
			if !ok {
				break
			}
			if r.otherHas(cx, e) {
				checkCollectionSize(cx, result.Add(cx, e))
			}
		}
	} else {
		r.eachKey(cx, func(e value.Value) bool {
			if t.Has(cx, e) {
				checkCollectionSize(cx, result.Add(cx, e))
			}
			return true
		})
	}
	return newSet(cx, result)
}

func setDifference(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "difference")
	r := getSetRecord(cx, arg(args, 0))
	var result *collection.Table
	if float64(t.Size()) <= r.size {
		// Snapshot keys before otherHas can mutate t, and build result directly.
		keys := t.Keys(cx)
		result = &collection.Table{}
		for _, e := range keys {
			if !r.otherHas(cx, e) {
				checkCollectionSize(cx, result.Append(cx, e, e))
			}
		}
	} else {
		result = t.Clone(cx)
		r.eachKey(cx, func(e value.Value) bool {
			result.Delete(cx, e)
			return true
		})
	}
	return newSet(cx, result)
}

func setSymmetricDifference(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "symmetricDifference")
	r := getSetRecord(cx, arg(args, 0))
	it, next := r.keysIterator(cx)
	result := t.Clone(cx)
	cx.IterateRecord(it, next, func(e value.Value) bool {
		if t.Has(cx, e) {
			result.Delete(cx, e)
		} else {
			checkCollectionSize(cx, result.Add(cx, e))
		}
		return true
	})
	return newSet(cx, result)
}

func setIsSubsetOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "isSubsetOf")
	r := getSetRecord(cx, arg(args, 0))
	if float64(t.Size()) > r.size {
		return value.False
	}
	c := t.Start()
	for {
		e, _, ok := t.Next(cx, &c)
		if !ok {
			return value.True
		}
		if !r.otherHas(cx, e) {
			return value.False
		}
	}
}

func setIsSupersetOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "isSupersetOf")
	r := getSetRecord(cx, arg(args, 0))
	if float64(t.Size()) < r.size {
		return value.False
	}
	result := true
	r.eachKey(cx, func(e value.Value) bool {
		result = t.Has(cx, e)
		return result
	})
	return value.Bool(result)
}

func setIsDisjointFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisSet(cx, this, "isDisjointFrom")
	r := getSetRecord(cx, arg(args, 0))
	if float64(t.Size()) <= r.size {
		c := t.Start()
		for {
			e, _, ok := t.Next(cx, &c)
			if !ok {
				return value.True
			}
			if r.otherHas(cx, e) {
				return value.False
			}
		}
	}
	result := true
	r.eachKey(cx, func(e value.Value) bool {
		result = !t.Has(cx, e)
		return result
	})
	return value.Bool(result)
}

// setIterationNative returns the method name of Set.prototype, which returns a Set Iterator of kind.
//
//go:noinline
func setIterationNative(name string, kind quiet.IterationKind) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		t := thisSet(cx, this, name)
		return value.ObjectValue(cx.NewIteratorObject(cx.Intrinsic(value.IntrinsicSetIteratorPrototype), quiet.NewSetIterator(t, kind)))
	}
}

// nativeObjectGroupBy is Object.groupBy.
var nativeObjectGroupBy = engine.RegisterNative(objectGroupBy)

func objectGroupBy(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	var keys []value.PropKey
	groups := map[value.PropKey]*value.Object{}
	limit := min(int64(collection.MaxEntries()), value.ListLimit[value.PropKey]())
	groupBy(cx, arg(args, 0), arg(args, 1), func(k, v value.Value) {
		pk := cx.ToPropertyKey(k)
		g, ok := groups[pk]
		if !ok {
			if len(keys) == cap(keys) || int64(len(keys)) >= limit {
				keys = engine.GrowList(cx, keys, limit)
			}
			g = cx.NewEmptyArrayWithRoom(value.MinElems)
			groups[pk] = g
			keys = append(keys, pk)
		}
		appendToGroup(cx, g, v)
	})
	o := cx.NewObject(nil)
	for _, k := range keys {
		cx.PollStep()
		cx.CreateDataPropertyOrThrow(o, k, value.ObjectValue(groups[k]))
	}
	return value.ObjectValue(o)
}
