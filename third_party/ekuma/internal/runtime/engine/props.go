// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// KeyValue returns the key k as a string or symbol value.
func (cx *ExecutionContext) KeyValue(k heap.PropKey) heap.Value {
	if k.Key() == nil {
		return cx.indexString(k.Idx())
	}
	return heap.ObjectValue(k.Key())
}

// KeyString describes the key k for messages.
func (ag *agent) KeyString(k heap.PropKey) wtf8.String {
	if k.Key() == nil {
		return wtf8.String(strconv.FormatUint(uint64(k.Idx()), 10))
	}
	if heap.ObjectKind(k.Key()) == heap.KindSymbol {
		return "Symbol(" + heap.ObjectRawString(k.Key()) + ")"
	}
	return k.Key().String()
}

// ToPropertyKey implements ToPropertyKey.
func (cx *ExecutionContext) ToPropertyKey(v heap.Value) heap.PropKey {
	if heap.ValueIsShortString(v) && !heap.ObjectIsInterned(heap.ValueRawObject(v)) {
		return cx.KeyOfString(heap.ValueShortText(v))
	}
	o := heap.ValueRawObject(v)
	if v.IsNumber() {
		if i, ok := heap.NumberIndex(v.Number()); ok {
			return heap.IndexKey(i)
		}
		return heap.NamedKey(cx.Intern(numconv.NumberToString(v.Number())))
	}
	if o == nil {
		return cx.KeyOfString("undefined")
	}
	switch heap.ObjectKind(o) {
	case heap.KindString:
		if c := o.String(); len(c) > 0 && c[0] >= '0' && c[0] <= '9' {
			if i, ok := heap.ObjectArrayIndex(o); ok {
				return heap.IndexKey(i)
			}
		}
		return heap.NamedKey(cx.stringKey(o))
	case heap.KindSymbol:
		return heap.NamedKey(o)
	}
	if v.IsObject() {
		return cx.ToPropertyKey(cx.ToPrimitive(v, HintString))
	}
	return cx.KeyOfString(cx.ToString(v))
}

// QueryKey returns ToPropertyKey(v) as a query key, which is valid until code runs or a property
// key is made.
func (cx *ExecutionContext) QueryKey(v heap.Value) heap.QueryKey {
	if o := heap.ValueRawObject(v); o != nil && heap.ObjectKind(o) == heap.KindString {
		if heap.ValueIsShortString(v) && !heap.ObjectIsInterned(o) {
			return heap.SpaceShortQueryKey(cx.space, v)
		}
		return heap.SpaceQueryStringKey(cx.space, o)
	}
	return heap.QueryKey(cx.ToPropertyKey(v))
}

// QueryProperty is HasProperty of o and k.
func (cx *ExecutionContext) QueryProperty(o *heap.Object, k heap.QueryKey) bool {
	if k.Missing() {
		return cx.queryMissing(o, k)
	}
	return cx.HasProperty(o, heap.PropKey(k))
}

// queryMissing is QueryProperty of o and k, which is missing.
func (cx *ExecutionContext) queryMissing(o *heap.Object, k heap.QueryKey) bool {
	if _, ok := cx.Quiet().HasPropertyPlain(o, k.Key()); ok {
		return false
	}
	return cx.HasProperty(o, cx.propKey(k))
}

// QueryOwnProperty is HasOwnProperty of o and k.
func (cx *ExecutionContext) QueryOwnProperty(o *heap.Object, k heap.QueryKey) bool {
	if k.Missing() {
		if !heap.ObjectDelegatesPropertyAccess(o) {
			if heap.ObjectHasGlobalSlots(o) {
				if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
					_, _, ok := heap.RealmPendingBuiltinGlobal(r, k.Key())
					return ok
				}
			}
			return false
		}
	} else if k.Key() != nil && heap.ObjectShape(o).Family() == heap.OrdinaryRoot {
		if _, ok := heap.ObjectShape(o).Lookup(k.Key()); ok {
			return true
		}
		if heap.ObjectHasGlobalSlots(o) {
			if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
				_, _, ok := heap.RealmPendingBuiltinGlobal(r, k.Key())
				return ok
			}
		}
		return false
	}
	return cx.HasOwnProperty(o, cx.propKey(k))
}

// getMissing is getNamed of v and k, which is missing.
func (cx *ExecutionContext) getMissing(v heap.Value, k heap.QueryKey) (heap.Value, *heap.Object) {
	start := cx.protoStart(v, heap.NamedKey(k.Key()))
	if _, ok := cx.Quiet().HasPropertyPlain(start, k.Key()); ok {
		return heap.Undefined, nil
	}
	return cx.getNamed(v, cx.propKey(k).Key(), nil)
}

// materializeFunction materializes the initial properties of function o, initializing %Function%
// intrinsics first if o is a sloppy function that needs caller/arguments getters.
func (cx *ExecutionContext) materializeFunction(o *heap.Object) {
	if heap.ObjectNeedsFunctionIntrinsics(o) {
		cx.contextOf(heap.ObjectFn(o).Code().Realm()).initBuiltinFamily(heap.FamilyFunction)
	}
	heap.RealmMaterialize(cx.realmPart, o)
}

// resolve prepares the exotic object o for an operation on its named properties.
func (cx *ExecutionContext) resolve(o *heap.Object) {
	if heap.ObjectClass(o) == heap.ClassLazy {
		cx.InitLazyObject(o)
		return
	}
	if heap.ObjectIsLazyPrototype(o) {
		cx.initLazyPrototype(o)
		return
	}
	if heap.ObjectFn(o) != nil && !heap.ObjectFn(o).IsMaterialized() {
		cx.materializeFunction(o)
	}
}

// resolveForKey materializes the own properties needed for key.
func (cx *ExecutionContext) resolveForKey(o *heap.Object, key *heap.Object) {
	if heap.ObjectClass(o) == heap.ClassLazy {
		cx.InitLazyObject(o)
		return
	}
	if heap.ObjectIsLazyPrototype(o) {
		if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmIntrinsic(r, heap.IntrinsicObjectPrototype) && !heap.IsObjectPrototypeKey(key) {
			return
		}
		cx.initLazyPrototype(o)
		return
	}
	if heap.ObjectFn(o) != nil && key != nil && heap.SpaceIsLazyKey(cx.space, key) {
		cx.materializeFunction(o)
	}
}

// NewLazyObject returns an ordinary object with prototype proto. The first operation that
// needs its own properties, or a call to [agent.InitLazyObject], runs init once.
func (cx *ExecutionContext) NewLazyObject(proto *heap.Object, init func(*ExecutionContext, *heap.Object)) *heap.Object {
	// A cached miss on an ordinary object must still run this object's initializer.
	return heap.NewExoticObject(heap.SpaceRootShape(cx.space, proto, cx.realmPart, heap.DelegatedRoot), heap.ClassLazy, init)
}

// InitLazyObject runs the init function of o, an object of [ExecutionContext.NewLazyObject], unless it has
// run already.
func (ag *agent) InitLazyObject(o *heap.Object) {
	if heap.ObjectClass(o) != heap.ClassLazy {
		return
	}
	init := heap.ObjectExtState(o).(func(*ExecutionContext, *heap.Object))
	cx := CreationContext(o)
	heap.SpaceEndLazy(cx.space, o)
	cx.Run(func() {
		init(cx, o)
	})
}

// protoStart returns the object at which a property lookup on the value v starts.
// It throws a TypeError for undefined and null.
func (cx *ExecutionContext) protoStart(v heap.Value, key heap.PropKey) *heap.Object {
	o := heap.ValueRawObject(v)
	if v.IsNumber() {
		return cx.Intrinsic(heap.IntrinsicNumberPrototype)
	}
	if o == nil {
		cx.ThrowTypeError("cannot read properties of undefined (reading '" + wtf8.DisplayUTF8(cx.KeyString(key)) + "')")
	}
	switch heap.ObjectKind(o) {
	case heap.KindFalse, heap.KindTrue:
		return cx.Intrinsic(heap.IntrinsicBooleanPrototype)
	case heap.KindSymbol:
		return cx.Intrinsic(heap.IntrinsicSymbolPrototype)
	case heap.KindBigInt:
		return cx.Intrinsic(heap.IntrinsicBigIntPrototype)
	case heap.KindNull:
		cx.ThrowTypeError("cannot read properties of " + cx.DisplayString(v) + " (reading '" + wtf8.DisplayUTF8(cx.KeyString(key)) + "')")
	case heap.KindString:
		if key.Key() != nil {
			return o
		}
		// The lookup of an index past the end of a string continues at the String.prototype of
		// the realm that looks it up, even when another realm made the string or all agents
		// share it.
		if uint(key.Idx()) >= uint(v.StringLength()) {
			return cx.Intrinsic(heap.IntrinsicStringPrototype)
		}
		if heap.ValueIsShortString(v) && !heap.ObjectIsInterned(o) {
			o = heap.ValueMaterializeString(v)
		}
	}
	return o
}

// getNamedAtSite reads a named property through the additional shapes recorded at the site.
func (cx *ExecutionContext) getNamedAtSite(v heap.Value, key *heap.Object, c *heap.PropCache) (heap.Value, *heap.Object) {
	if o := heap.ValueRawObject(v); o != nil {
		if h, prop, ok, refill, rotate := c.LookupRead(cx.space, o); ok {
			if validateExec {
				cx.checkRememberedRead(v, key, h, prop)
			}
			if refill && heap.RealmCanCacheReadSlot(cx.realmPart, o, h, prop) {
				return heap.SpaceRefillNamedSlot(cx.space, o, h, prop, c, rotate)
			}
			val, getter, _ := heap.SpaceReadNamedSlot(cx.space, o, h, prop, nil)
			return val, getter
		}
	}
	return cx.getNamed(v, key, c)
}

// getNamed returns the named property key of v. A non-nil getter is one that getNamed did not
// call; the caller has to call it with v as this.
// getNamed fills c, which may be nil, when the lookup can be repeated from the cache.
func (cx *ExecutionContext) getNamed(v heap.Value, key *heap.Object, c *heap.PropCache) (val heap.Value, getter *heap.Object) {
	if o := heap.ValueRawObject(v); o != nil && heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyGet(o, heap.NamedKey(key), v), nil
	}
	start := cx.protoStart(v, heap.NamedKey(key))
	if heap.ObjectClass(start) == heap.ClassTypedArray && key == cx.Key(heap.KeyLength) && c != nil {
		// The cache says that the length is the original getter, whose result needs no call.
		e := c.First()
		if e.Shape() != heap.ObjectShape(start) {
			e = c.Second()
		}
		if e.Shape() == heap.ObjectShape(start) && e.Kind() == heap.CacheGetter && e.Epoch() == heap.SpaceProtoEpoch(cx.space) && e.Holder() == heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicTypedArrayPrototypeLengthGetter) {
			n := float64(heap.TypedArrayLength(start))
			if validateExec {
				cx.checkTypedArrayLengthHit(nil, 0, v, n)
			}
			return heap.Number(n), nil
		}
	}
	s, epoch := heap.ObjectShape(start), heap.SpaceProtoEpoch(cx.space)
	r := heap.RealmLookup(cx.realmPart, start, key)
	switch r.Kind() {
	case heap.LookupDelegate:
		return cx.getProp(r.Holder(), heap.NamedKey(key), v), nil
	case heap.LookupLength:
		return r.Length(cx, v), nil
	case heap.LookupAbsent, heap.LookupNumericMiss:
		if c != nil && heap.RealmCanCacheShape(cx.realmPart, heap.ObjectShape(start)) {
			// Both misses are stable for this shape and prototype epoch.
			c.RememberAbsent(cx.space, heap.ObjectShape(start))
		}
		return heap.Undefined, nil
	case heap.LookupSlot:
		pending := heap.ObjectIsPendingGlobalSlot(r.Holder(), r.Prop())
		val, getter, displaced := cx.readNamedSlot(start, r.Holder(), r.Prop(), c)
		if displaced && start == heap.ValueRawObject(v) && heap.ObjectKind(start) == heap.KindObject && heap.ObjectClass(start) == heap.ClassObject && !heap.ObjectIsExotic(start) &&
			s == heap.ObjectShape(start) && s.Space() == cx.space && epoch == heap.SpaceProtoEpoch(cx.space) && !pending {
			c.RememberRead(cx.space, start, r.Holder(), r.Prop())
		}
		return val, getter
	}
	panic("engine: unknown named lookup result")
}

func (cx *ExecutionContext) readNamedSlot(start, holder *heap.Object, p heap.Prop, c *heap.PropCache) (heap.Value, *heap.Object, bool) {
	if c != nil && !heap.RealmCanCacheReadSlot(cx.realmPart, start, holder, p) {
		c = nil
	}
	val, getter, displaced := heap.SpaceReadNamedSlot(cx.space, start, holder, p, c)
	if heap.ValueIsPendingGlobal(val) {
		cx.contextOf(heap.ObjectCreationRealm(holder)).initBuiltinFamily(heap.ValuePendingGlobalFamily(val))
		return heap.SpaceReadNamedSlot(cx.space, start, holder, p, c)
	}
	return val, getter, displaced
}

func (cx *ExecutionContext) readPendingGlobal(holder *heap.Object, p heap.Prop, family heap.BuiltinFamily) heap.Value {
	cx.contextOf(heap.ObjectCreationRealm(holder)).initBuiltinFamily(family)
	return heap.ObjectSlotValue(holder, p)
}

// GetV returns the named property key of v, calling a getter.
func (cx *ExecutionContext) GetV(v heap.Value, key *heap.Object) heap.Value {
	if v.IsObject() && heap.ObjectShape(heap.ValueRawObject(v)).Family() == heap.OrdinaryRoot {
		return cx.getProp(heap.ValueRawObject(v), heap.NamedKey(key), v)
	}
	val, getter := cx.getNamed(v, key, nil)
	if getter != nil {
		return cx.Call(getter, v)
	}
	return val
}

// PropertyCache remembers where [ExecutionContext.GetVCached] found a property, so that looking up the same key
// again on values with the same layout is fast. The zero value is empty.
type PropertyCache struct {
	realm *realm
	key   heap.PropKey
	c     heap.PropCache
}

// GetVCached implements GetV(v, k), using and updating c.
func (cx *ExecutionContext) GetVCached(v heap.Value, k heap.PropKey, c *PropertyCache) heap.Value {
	if k.Key() == nil {
		return cx.Index(v, k.Idx())
	}
	// A primitive inherits from the intrinsics of the realm performing the read.
	if c.realm != cx.realm || c.key != k {
		*c = PropertyCache{
			realm: cx.realm,
			key:   k,
		}
	}
	if o := heap.ValueRawObject(v); o != nil {
		e := c.c.First()
		if heap.ObjectShape(o) != e.Shape() {
			e = c.c.Second()
		}
		if heap.ObjectShape(o) == e.Shape() {
			if e.Kind() == heap.CacheOwn {
				if validateExec {
					cx.checkEntryRead(nil, 0, v, o, k.Key(), e)
				}
				return e.OwnValue(o)
			}
			if e.Epoch() == heap.SpaceProtoEpoch(cx.space) {
				switch e.Kind() {
				case heap.CacheProto:
					if validateExec {
						cx.checkEntryRead(nil, 0, v, o, k.Key(), e)
					}
					return *e.Ref()
				case heap.CacheGetter:
					if validateExec {
						cx.checkGetterHit(nil, 0, v, k.Key(), e.Holder())
					}
					return cx.Call(e.Holder(), v)
				}
			}
			if e.Kind() == heap.CacheOwnGetter {
				if validateExec {
					cx.checkOwnGetterHit(nil, 0, v, k.Key(), o, e.Slot())
				}
				if g := heap.ObjectAccessorAt(o, e.Slot()).Getter(); g != nil {
					return cx.Call(g, v)
				}
				return heap.Undefined
			}
		}
	}
	val, getter := cx.getNamedAtSite(v, k.Key(), &c.c)
	if getter != nil {
		return cx.Call(getter, v)
	}
	return val
}

// Index returns v[i], calling a getter.
func (cx *ExecutionContext) Index(v heap.Value, i uint32) heap.Value {
	val, getter := cx.getIndex(v, i)
	if getter != nil {
		return cx.Call(getter, v)
	}
	return val
}

// getIndex returns the property of v whose key is the array index i, or the getter to call.
func (cx *ExecutionContext) getIndex(v heap.Value, i uint32) (heap.Value, *heap.Object) {
	start := heap.ValueRawObject(v)
	if v.IsObject() {
		if heap.ObjectClass(start) == heap.ClassTypedArray {
			return cx.typedArrayGet(start, i), nil
		}
	} else if v.IsString() {
		if uint(i) < uint(v.StringLength()) {
			return cx.UnitString(v.UnitAt(cx, int(i))), nil
		}
		start = cx.Intrinsic(heap.IntrinsicStringPrototype)
	} else {
		start = cx.protoStart(v, heap.IndexKey(i))
	}
	for step, h := int64(0), start; h != nil; step, h = step+1, heap.ObjectShape(h).Proto() {
		cx.PollAt(step)
		if e, ok := heap.ObjectElementAt(h, i); ok {
			return e, nil
		}
		if heap.ObjectIndicesInElements(h) {
			continue
		}
		if heap.ObjectDelegatesPropertyAccess(h) {
			return cx.getProp(h, heap.IndexKey(i), v), nil
		}
		if heap.ObjectClass(h) == heap.ClassTypedArray {
			// An integer-indexed object answers for every index and never defers to its prototype.
			return cx.typedArrayGet(h, i), nil
		}
		if heap.ObjectClass(h) == heap.ClassString {
			s := heap.ObjectExtState(h).(*heap.Object)
			if uint(i) < uint(heap.ObjectStringLength(s)) {
				return cx.UnitString(heap.ObjectUnitAt(s, cx, int(i))), nil
			}
		}
		if heap.ObjectIsSparse(h) {
			if p, ok := heap.ObjectShape(h).Lookup(heap.SpaceIndexKey(cx.space, i)); ok {
				val := heap.ObjectSlotValue(h, p)
				if p.Flags()&heap.FlagAccessor != 0 {
					return heap.Undefined, heap.ValueAccessor(val).Getter()
				}
				if u := mappedParam(h, i); u != nil {
					return u.Get(), nil
				}
				return val, nil
			}
		}
	}
	return heap.Undefined, nil
}

// GetOwnProperty implements [[GetOwnProperty]].
func (cx *ExecutionContext) GetOwnProperty(o *heap.Object, k heap.PropKey) (heap.PropDesc, bool) {
	return cx.getOwnProperty(o, k, true)
}

// ownPropertyAttrs holds the attributes (and setter for accessors) of an own property without
// its data value.
type ownPropertyAttrs struct {
	accessor     bool
	writable     bool
	enumerable   bool
	configurable bool
	setter       *heap.Object
}

// getOwnPropertyAttrs returns the attributes of o's own property k without resolving a pending
// global value.
func (cx *ExecutionContext) getOwnPropertyAttrs(o *heap.Object, k heap.PropKey) (ownPropertyAttrs, bool) {
	d, ok := cx.getOwnProperty(o, k, false)
	if !ok {
		return ownPropertyAttrs{}, false
	}
	var setter *heap.Object
	if d.IsAccessor() {
		setter = d.Setter()
	}
	return ownPropertyAttrs{
		accessor:     d.IsAccessor(),
		writable:     d.Writable(),
		enumerable:   d.Enumerable(),
		configurable: d.Configurable(),
		setter:       setter,
	}, true
}

// getOwnPropertyUnresolved returns o's own property descriptor without resolving a pending
// global value.
func (cx *ExecutionContext) getOwnPropertyUnresolved(o *heap.Object, k heap.PropKey) (heap.PropDesc, bool) {
	return cx.getOwnProperty(o, k, false)
}

// getOwnProperty can leave a global value pending for operations that use only its attributes.
func (cx *ExecutionContext) getOwnProperty(o *heap.Object, k heap.PropKey, resolvePending bool) (heap.PropDesc, bool) {
	if validateExec && k.Key() != nil && heap.ObjectKind(k.Key()) == heap.KindString && !heap.ObjectIsInterned(k.Key()) {
		panic("engine: property key that is not interned")
	}
	if heap.ObjectIsExotic(o) {
		switch heap.ObjectClass(o) {
		case heap.ClassProxy:
			return cx.proxyGetOwnProperty(o, k)
		case heap.ClassModuleNamespace:
			if cx.isNamespaceExportKey(o, k) {
				return cx.namespaceGetOwnProperty(o, k)
			}
		case heap.ClassTypedArray:
			if k.Key() != nil && heap.IsCanonicalNumericString(k.Key()) {
				return heap.PropDesc{}, false
			}
		default:
			cx.resolveForKey(o, k.Key())
		}
	}
	name := k.Key()
	if name == nil {
		if e, ok := heap.ObjectElementAt(o, k.Idx()); ok {
			return heap.DataDesc(e, heap.FlagsData), true
		}
		switch heap.ObjectClass(o) {
		case heap.ClassTypedArray:
			if v := cx.typedArrayGet(o, k.Idx()); !v.IsUndefined() {
				return heap.DataDesc(v, heap.TypedArrayFlags(o)), true
			}
			return heap.PropDesc{}, false
		case heap.ClassString:
			s := heap.ObjectExtState(o).(*heap.Object)
			if uint(k.Idx()) < uint(heap.ObjectStringLength(s)) {
				return heap.DataDesc(cx.UnitString(heap.ObjectUnitAt(s, cx, int(k.Idx()))), heap.FlagEnumerable), true
			}
		}
		if !heap.ObjectIsSparse(o) {
			return heap.PropDesc{}, false
		}
		if u := mappedParam(o, k.Idx()); u != nil {
			p, ok := heap.ObjectShape(o).Lookup(heap.RealmIndexName(cx.realmPart, k.Idx()))
			if validateExec && !ok {
				panic("engine: mapped argument missing from shape")
			}
			return heap.DataDesc(u.Get(), p.Flags()), true
		}
		name = heap.SpaceIndexKey(cx.space, k.Idx())
		if name == nil {
			return heap.PropDesc{}, false
		}
	} else {
		if name == cx.Key(heap.KeyLength) && heap.ObjectKind(o) == heap.KindArray {
			flags := heap.FlagWritable
			if heap.ObjectIsFrozenLength(o) {
				flags = 0
			}
			return heap.DataDesc(heap.Number(float64(heap.ObjectLength(o))), flags), true
		}
	}
	p, ok := heap.ObjectShape(o).Lookup(name)
	if !ok {
		if heap.ObjectHasGlobalSlots(o) {
			if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
				if spec, id, pending := heap.RealmPendingBuiltinGlobal(r, name); pending {
					if !resolvePending {
						return heap.DataDesc(heap.RealmBuiltinGlobalInitialValue(r, id), spec.Flags), true
					}
					p, val := heap.RealmMaterializePendingGlobalSlot(r, id, name)
					if heap.ValueIsPendingGlobal(val) {
						val = cx.readPendingGlobal(o, p, spec.Family)
					}
					return heap.DataDesc(val, p.Flags()), true
				}
			}
		}
		return heap.PropDesc{}, false
	}
	if p.Flags()&heap.FlagAccessor != 0 {
		return heap.AccessorDesc(heap.ObjectAccessorAt(o, p.Slot()), p.Flags()), true
	}
	val := heap.ObjectSlotValue(o, p)
	if resolvePending && heap.ValueIsPendingGlobal(val) {
		val = cx.readPendingGlobal(o, p, heap.ValuePendingGlobalFamily(val))
	}
	return heap.DataDesc(val, p.Flags()), true
}

// HasOwnProperty reports whether o has the own property k.
func (cx *ExecutionContext) HasOwnProperty(o *heap.Object, k heap.PropKey) bool {
	if k.Key() == nil {
		if heap.ObjectIndicesInElements(o) {
			return heap.ObjectHasElementAt(o, k.Idx())
		}
	} else if heap.ObjectShape(o).Family() == heap.OrdinaryRoot {
		if _, ok := heap.ObjectShape(o).Lookup(k.Key()); ok {
			return true
		}
		if heap.ObjectHasGlobalSlots(o) {
			if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
				_, _, ok := heap.RealmPendingBuiltinGlobal(r, k.Key())
				return ok
			}
		}
		return false
	}
	_, ok := cx.getOwnPropertyAttrs(o, k)
	return ok
}

// HasProperty implements [[HasProperty]].
func (cx *ExecutionContext) HasProperty(o *heap.Object, k heap.PropKey) bool {
	for i, h := int64(0), o; h != nil; i, h = i+1, heap.ObjectShape(h).Proto() {
		cx.PollAt(i)
		if heap.ObjectIsExotic(h) {
			switch heap.ObjectClass(h) {
			case heap.ClassProxy:
				return cx.proxyHas(h, k)
			case heap.ClassModuleNamespace:
				if cx.isNamespaceExportKey(h, k) {
					return cx.namespaceHas(h, k)
				}
			case heap.ClassTypedArray:
				if isNumericKey(k) {
					return k.Key() == nil && heap.TypedArrayHas(h, k.Idx())
				}
			}
		}
		if cx.HasOwnProperty(h, k) {
			return true
		}
	}
	return false
}

// ProtoOf implements [[GetPrototypeOf]].
func (cx *ExecutionContext) ProtoOf(o *heap.Object) *heap.Object {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyGetPrototypeOf(o)
	}
	return heap.ObjectShape(o).Proto()
}

// getProp implements [[Get]] with a receiver.
func (cx *ExecutionContext) getProp(o *heap.Object, k heap.PropKey, receiver heap.Value) heap.Value {
	for i, h := int64(0), o; h != nil; i, h = i+1, heap.ObjectShape(h).Proto() {
		cx.PollAt(i)
		if k.Key() != nil && heap.ObjectShape(h).Family() == heap.OrdinaryRoot {
			if p, ok := heap.ObjectShape(h).Lookup(k.Key()); ok {
				v, getter, _ := cx.readNamedSlot(o, h, p, nil)
				if getter != nil {
					return cx.Call(getter, receiver)
				}
				return v
			}
			if !heap.ObjectHasGlobalSlots(h) {
				continue
			}
		}
		if heap.ObjectClass(h) == heap.ClassProxy {
			return cx.proxyGet(h, k, receiver)
		}
		if heap.ObjectClass(h) == heap.ClassModuleNamespace && cx.isNamespaceExportKey(h, k) {
			return cx.namespaceGet(h, k)
		}
		if heap.ObjectClass(h) == heap.ClassTypedArray && isNumericKey(k) {
			if k.Key() != nil {
				return heap.Undefined
			}
			return cx.typedArrayGet(h, k.Idx())
		}
		d, ok := cx.GetOwnProperty(h, k)
		if !ok {
			continue
		}
		if d.IsAccessor() {
			if d.Getter() == nil {
				return heap.Undefined
			}
			return cx.Call(d.Getter(), receiver)
		}
		return d.Value()
	}
	return heap.Undefined
}

// setArrayLength implements ArraySetLength for a length that is already converted.
// It reports false when an element could not be deleted or the length is not writable.
func (cx *ExecutionContext) setArrayLength(o *heap.Object, n uint32) bool {
	if n == heap.ObjectLength(o) {
		return true
	}
	if heap.ObjectIsFrozenLength(o) {
		return false
	}
	if n > heap.ObjectLength(o) {
		heap.ObjectGrowLength(o, n)
		return true
	}
	ok := true
	if heap.ObjectIsSparse(o) {
		// Delete the stored index properties from the end, stopping at one that is not configurable.
		var idxs []uint32
		for i, k := range heap.ObjectShape(o).Keys() {
			cx.PollAt(int64(i))
			if heap.ObjectKind(k) != heap.KindString {
				continue
			}
			if idx, isIdx := heap.StringIndex(heap.ObjectRawString(k)); isIdx && idx >= n {
				idxs = append(idxs, idx)
			}
		}
		heap.SortUint32(&cx.Poller, idxs)
		var p poll.Pacer
		for _, idx := range slices.Backward(idxs) {
			p.Step(cx)
			k := heap.SpaceIndexKey(cx.space, idx)
			p, found := heap.ObjectShape(o).Lookup(k)
			if validateExec && !found {
				panic("engine: sparse index key missing from shape")
			}
			if p.Flags()&heap.FlagConfigurable == 0 {
				n = idx + 1
				ok = false
				break
			}
			heap.SpaceRemove(cx.space, o, k)
		}
	}
	heap.PollerTruncateElements(&cx.space.Poller, o, n)
	return ok
}

// truncateArray sets the length of the array o to n, which is no greater than its length, when
// that only removes elements: the length is writable and every index property is an element. It
// reports whether it set the length.
func (cx *ExecutionContext) truncateArray(o *heap.Object, n uint32) bool {
	if heap.ObjectIsFrozenLength(o) || heap.ObjectIsSparse(o) {
		return false
	}
	heap.PollerTruncateElements(&cx.space.Poller, o, n)
	return true
}

// setNamed stores val as the named property key of v. When the property has a setter, setNamed returns it
// and the caller has to call it with v as this. ok is false when the store was refused,
// which is a TypeError in strict code.
func (cx *ExecutionContext) setNamed(v heap.Value, key *heap.Object, val heap.Value, c *heap.PropCache) (setter *heap.Object, ok bool) {
	o := heap.ValueRawObject(v)
	start := o
	if !v.IsObject() {
		if v.IsNullish() {
			cx.ThrowTypeError("cannot set properties of " + cx.DisplayString(v) + " (setting '" + wtf8.DisplayUTF8(cx.KeyString(heap.NamedKey(key))) + "')")
		}
		start = cx.protoStart(v, heap.NamedKey(key))
		c = nil
	} else {
		if heap.ObjectIsLazyPrototype(o) {
			// The initial properties of a lazy prototype precede every property that a store adds.
			cx.initLazyPrototype(o)
		}
		if heap.ObjectShape(o).Family() == heap.LazyFunctionRoot {
			// The initial properties of a function precede every property that a store adds.
			cx.materializeFunction(o)
		}
	}
	r := heap.RealmLookup(cx.realmPart, start, key)
	switch r.Kind() {
	case heap.LookupDelegate, heap.LookupNumericMiss:
		return nil, cx.setProp(r.Holder(), heap.NamedKey(key), val, v)
	case heap.LookupLength:
		if heap.ObjectKind(r.Holder()) == heap.KindString {
			return nil, false
		}
		if r.Holder() == o {
			return nil, cx.setArrayLengthValue(o, val)
		}
		return nil, cx.setProp(r.Holder(), heap.NamedKey(key), val, v)
	case heap.LookupSlot, heap.LookupAbsent:
	default:
		panic("engine: unknown named lookup result")
	}
	if r.Kind() == heap.LookupSlot {
		p := r.Prop()
		if p.Flags()&heap.FlagAccessor != 0 {
			setter := heap.ObjectAccessorAt(r.Holder(), p.Slot()).Setter()
			if setter != nil && c != nil && r.Holder() != o && !heap.ObjectShape(o).Private() &&
				heap.RealmCanCacheShape(cx.realmPart, heap.ObjectShape(o)) && heap.RealmCanCacheObject(cx.realmPart, setter) {
				c.Keep(heap.ObjectShape(o))
				c.SetSetter(heap.ObjectShape(o), setter, heap.SpaceProtoEpoch(cx.space))
			}
			return setter, setter != nil
		}
		if p.Flags()&heap.FlagWritable == 0 {
			return nil, false
		}
		if r.Holder() == o {
			heap.ObjectStoreData(o, p, val)
			if c != nil && heap.RealmCanCacheShape(cx.realmPart, heap.ObjectShape(o)) {
				c.Keep(heap.ObjectShape(o))
				c.SetOwn(heap.ObjectShape(o), p.Slot())
			}
			return nil, true
		}
	}
	if !v.IsObject() || !heap.ObjectIsExtensible(o) {
		return nil, false
	}
	old := heap.ObjectShape(o)
	heap.SpaceAdd(cx.space, o, key, val, heap.FlagsData)
	if c != nil && !old.Private() && !heap.ObjectShape(o).Private() && !heap.ObjectIsProto(o) &&
		heap.RealmCanCacheShape(cx.realmPart, old) && heap.RealmCanCacheShape(cx.realmPart, heap.ObjectShape(o)) {
		c.Keep(old)
		c.SetAdd(old, heap.ObjectShape(o), heap.SpaceProtoEpoch(cx.space))
	}
	return nil, true
}

// setArrayLengthValue implements the store of an arbitrary value to the length of an array.
func (cx *ExecutionContext) setArrayLengthValue(o *heap.Object, val heap.Value) bool {
	if heap.ObjectIsFrozenLength(o) {
		return false
	}
	return cx.setArrayLength(o, cx.toArrayLength(val))
}

// toArrayLength converts val to a new array length as ArraySetLength does, throwing a RangeError when
// val is not a valid length.
func (cx *ExecutionContext) toArrayLength(val heap.Value) uint32 {
	// ArraySetLength converts the value by ToUint32 and then by ToNumber. Only an object can observe the
	// second conversion.
	n := cx.ToNumber(val)
	u := numconv.ToUint32(n)
	if val.IsObject() {
		n = cx.ToNumber(val)
	}
	if float64(u) != n {
		cx.ThrowRangeError("invalid array length")
	}
	return u
}

// checkElemsBoxable throws a RangeError when boxing the elements of o needs more boxed storage
// than [heap.MaxValueSliceLen] allows.
func (cx *ExecutionContext) checkElemsBoxable(o *heap.Object) {
	if heap.ObjectElemsOverflow(o, int64(heap.ObjectElemCount(o)), false) {
		cx.ThrowRangeError("invalid array length")
	}
}

// setIndex stores val as the property of v whose key is the array index i. It calls any setter
// itself, so setter is always nil. ok is false when the store was refused.
func (cx *ExecutionContext) setIndex(v heap.Value, i uint32, val heap.Value) (setter *heap.Object, ok bool) {
	o := heap.ValueRawObject(v)
	if !v.IsObject() {
		if v.IsNullish() {
			cx.ThrowTypeError("cannot set properties of " + cx.DisplayString(v) + " (setting '" + wtf8.DisplayUTF8(cx.KeyString(heap.IndexKey(i))) + "')")
		}
		if o != nil && heap.ObjectKind(o) == heap.KindString && int64(i) < int64(v.StringLength()) {
			return nil, false
		}
		// Only an inherited setter or a proxy can observe the store.
		return nil, cx.setProp(cx.protoStart(v, heap.IndexKey(i)), heap.IndexKey(i), val, v)
	}
	if heap.ObjectHasElementAt(o, i) {
		if heap.ObjectElemOverflows(o, i, val, heap.FlagsData) {
			cx.ThrowRangeError("invalid array length")
		}
		heap.ObjectStoreElement(o, i, val)
		return nil, true
	}
	if heap.ObjectClass(o) == heap.ClassTypedArray {
		return nil, cx.typedArraySet(o, i, val)
	}
	// Anything but a plain store into a plain object or array takes the general path.
	if heap.ObjectIndicesInElements(o) && heap.ObjectInheritsNoIndex(o) {
		if heap.ObjectElemOverflows(o, i, val, heap.FlagsData) {
			cx.ThrowRangeError("invalid array length")
		}
		return nil, heap.RealmAddIndex(cx.realmPart, o, i, val, heap.FlagsData)
	}
	if stored, handled := heap.RealmSetSparseIndex(cx.realmPart, o, i, val); handled {
		return nil, stored
	}
	return nil, cx.setProp(o, heap.IndexKey(i), val, v)
}

// setProp implements [[Set]] with a receiver. It reports false when the store was refused.
func (cx *ExecutionContext) setProp(o *heap.Object, k heap.PropKey, val heap.Value, receiver heap.Value) bool {
	var d ownPropertyAttrs
	found := false
	for i, h := int64(0), o; h != nil; i, h = i+1, heap.ObjectShape(h).Proto() {
		cx.PollAt(i)
		if heap.ObjectClass(h) == heap.ClassProxy {
			return cx.proxySet(h, k, val, receiver)
		}
		if heap.ObjectClass(h) == heap.ClassModuleNamespace {
			return false
		}
		if heap.ObjectClass(h) == heap.ClassTypedArray && isNumericKey(k) {
			if heap.TypedArrayImmutable(h) {
				return false
			}
			if k.Key() != nil {
				cx.typedArraySetNamed(h, val, receiver)
				return true
			}
			if heap.ValueRawObject(receiver) == h {
				cx.typedArraySetElement(heap.ObjectExtState(h).(*heap.TypedArray), k.Idx(), val)
				return true
			}
			if !heap.TypedArrayHas(h, k.Idx()) {
				return true
			}
		}
		if d, found = cx.getOwnPropertyAttrs(h, k); found {
			break
		}
	}
	if found && d.accessor {
		if d.setter == nil {
			return false
		}
		cx.Call(d.setter, receiver, val)
		return true
	}
	if found && !d.writable {
		return false
	}
	if !receiver.IsObject() {
		return false
	}
	r := heap.ValueRawObject(receiver)
	if o == heap.RealmGlobal(&cx.realm.realmPart) && r == heap.RealmGlobalThis(&cx.realm.realmPart) {
		// A global binding stores on the backing object even after detachment.
		r = o
	}
	if existing, ok := cx.getOwnPropertyAttrs(r, k); ok {
		if existing.accessor || !existing.writable {
			return false
		}
		return cx.defineOwnProperty(r, k, heap.ValueDesc(val))
	}
	return cx.defineOwnProperty(r, k, heap.DataDesc(val, heap.FlagsData))
}

// Set stores val as the property k of o and throws a TypeError when the store is refused.
func (cx *ExecutionContext) Set(o *heap.Object, k heap.PropKey, val heap.Value) {
	if !cx.setProp(o, k, val, heap.RawObjectValue(o)) {
		cx.ThrowTypeError("cannot assign to read only property '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "'")
	}
}

// defineOwnProperty implements [[DefineOwnProperty]]. It reports false when the definition is refused.
func (cx *ExecutionContext) defineOwnProperty(o *heap.Object, k heap.PropKey, d heap.PropDesc) bool {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyDefineOwnProperty(o, k, d)
	}
	if heap.ObjectClass(o) == heap.ClassModuleNamespace && cx.isNamespaceExportKey(o, k) {
		return cx.namespaceDefineOwnProperty(o, k, d)
	}
	if heap.ObjectClass(o) == heap.ClassTypedArray && isNumericKey(k) {
		return k.Key() == nil && cx.typedArrayDefine(o, k.Idx(), d)
	}
	if heap.ObjectClass(o) == heap.ClassString && k.Key() == nil {
		s := heap.ObjectExtState(o).(*heap.Object)
		if uint(k.Idx()) < uint(heap.ObjectStringLength(s)) {
			cur := heap.DataDesc(cx.UnitString(heap.ObjectUnitAt(s, cx, int(k.Idx()))), heap.FlagEnumerable)
			return heap.NonConfigurableCompatible(cx, &cur, &d)
		}
	}
	if heap.ObjectKind(o) == heap.KindArray && k.Key() == cx.Key(heap.KeyLength) {
		return cx.defineArrayLength(o, d)
	}
	if k.Key() == nil {
		if u := mappedParam(o, k.Idx()); u != nil {
			return cx.defineMappedArgument(o, k.Idx(), u, d)
		}
	}
	cur, exists := cx.getOwnPropertyUnresolved(o, k)
	if !exists {
		if !heap.ObjectIsExtensible(o) {
			return false
		}
		if heap.ObjectKind(o) == heap.KindArray && k.Key() == nil && k.Idx() >= heap.ObjectLength(o) && heap.ObjectIsFrozenLength(o) {
			return false
		}
		if heap.ObjectIsExotic(o) {
			// The initial properties of a function or lazy prototype precede every property that is defined later.
			cx.resolve(o)
		}
		var val heap.Value
		var flags uint8
		if d.IsAccessor() {
			val, flags = d.NewAccessorProperty()
		} else {
			val, flags = d.NewData()
		}
		if k.Key() == nil {
			if heap.ObjectElemOverflows(o, k.Idx(), val, flags) {
				cx.ThrowRangeError("invalid array length")
			}
			return heap.RealmAddIndex(cx.realmPart, o, k.Idx(), val, flags)
		}
		heap.SpaceAdd(cx.space, o, k.Key(), val, flags)
		return true
	}

	// ValidateAndApplyPropertyDescriptor for an existing property.
	if !cur.Configurable() {
		if !cur.Writable() && d.HasValue() && heap.ValueIsPendingGlobal(cur.Value()) {
			cur, _ = cx.GetOwnProperty(o, k)
		}
		if !heap.NonConfigurableCompatible(cx, &cur, &d) {
			return false
		}
	}

	// Merge the fields that are present into the current property.
	var val heap.Value
	var flags uint8
	if d.KeepsData(&cur) {
		val, flags = d.RedefinedData(&cur)
	} else {
		val, flags = d.RedefinedProperty(&cur)
	}
	if k.Key() == nil {
		if heap.ObjectElemOverflows(o, k.Idx(), val, flags) {
			cx.ThrowRangeError("invalid array length")
		}
	}
	heap.RealmReplaceOwn(cx.realmPart, o, k, val, flags)
	return true
}

// defineArrayLength implements ArraySetLength.
func (cx *ExecutionContext) defineArrayLength(o *heap.Object, d heap.PropDesc) bool {
	n := heap.ObjectLength(o)
	if d.HasValue() {
		n = cx.toArrayLength(d.Value())
	}
	if d.IsAccessor() {
		return false
	}
	if d.Configurable() {
		return false
	}
	if d.Enumerable() {
		return false
	}
	frozen := heap.ObjectIsFrozenLength(o)
	if frozen && d.Writable() {
		return false
	}
	ok := true
	if n != heap.ObjectLength(o) {
		if frozen {
			return false
		}
		ok = cx.setArrayLength(o, n)
	}
	if d.HasWritable() && !d.Writable() {
		cx.checkElemsBoxable(o)
		heap.ObjectFreezeLength(o)
	}
	return ok
}

// DeleteProp implements [[Delete]]. It reports false when the property is not configurable.
func (cx *ExecutionContext) DeleteProp(o *heap.Object, k heap.PropKey) bool {
	if heap.ObjectIsExotic(o) {
		switch heap.ObjectClass(o) {
		case heap.ClassProxy:
			return cx.proxyDelete(o, k)
		case heap.ClassModuleNamespace:
			if cx.isNamespaceExportKey(o, k) {
				return cx.namespaceDelete(o, k)
			}
		case heap.ClassTypedArray:
			if k.Key() != nil && heap.IsCanonicalNumericString(k.Key()) {
				return true
			}
		default:
			cx.resolveForKey(o, k.Key())
		}
	}
	if k.Key() == nil {
		if heap.ObjectHasElementAt(o, k.Idx()) {
			if !heap.RealmDeleteElement(cx.realmPart, o, k.Idx()) {
				cx.ThrowRangeError("invalid array length")
			}
			return true
		}
		switch heap.ObjectClass(o) {
		case heap.ClassTypedArray:
			return !heap.TypedArrayHas(o, k.Idx())
		case heap.ClassString:
			if uint(k.Idx()) < uint(heap.ObjectStringLength(heap.ObjectExtState(o).(*heap.Object))) {
				return false
			}
		}
		if !heap.ObjectIsSparse(o) {
			return true
		}
		if mappedParam(o, k.Idx()) != nil {
			return cx.deleteMappedArgument(o, k.Idx())
		}
		name := heap.SpaceIndexKey(cx.space, k.Idx())
		if name == nil {
			return true
		}
		p, ok := heap.ObjectShape(o).Lookup(name)
		return !ok || cx.deleteOwnSlot(o, name, p)
	}
	if k.Key() == cx.Key(heap.KeyLength) && heap.ObjectKind(o) == heap.KindArray {
		return false
	}
	p, ok := heap.ObjectShape(o).Lookup(k.Key())
	if !ok {
		if heap.ObjectHasGlobalSlots(o) {
			if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
				if spec, id, pending := heap.RealmPendingBuiltinGlobal(r, k.Key()); pending {
					if spec.Flags&heap.FlagConfigurable == 0 {
						return false
					}
					heap.RealmClearCanonicalGlobalID(r, id)
					return true
				}
			}
		}
		return true
	}
	if !cx.deleteOwnSlot(o, k.Key(), p) {
		return false
	}
	if heap.ObjectHasGlobalSlots(o) {
		if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
			heap.RealmClearCanonicalGlobal(r, k.Key())
		}
	}
	return true
}

func (cx *ExecutionContext) deleteOwnSlot(o *heap.Object, key *heap.Object, p heap.Prop) bool {
	if p.Flags()&heap.FlagConfigurable == 0 {
		return false
	}
	heap.SpaceRemove(cx.space, o, key)
	return true
}

// OwnKeys implements [[OwnPropertyKeys]]: array indices in ascending order,
// then strings and then symbols, each in the order of creation.
func (cx *ExecutionContext) OwnKeys(o *heap.Object) []heap.PropKey {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyOwnKeys(o)
	}
	if heap.ObjectClass(o) == heap.ClassModuleNamespace {
		return cx.namespaceOwnKeys(o)
	}
	if heap.ObjectIsExotic(o) {
		cx.resolve(o)
	}
	var indices int
	switch heap.ObjectClass(o) {
	case heap.ClassString:
		indices = heap.ObjectStringLength(heap.ObjectExtState(o).(*heap.Object))
	case heap.ClassTypedArray:
		indices = heap.TypedArrayLength(o)
	}
	var globalRealm *heap.RealmPart
	var extra int
	if heap.ObjectKind(o) == heap.KindArray {
		extra++
	}
	if heap.ObjectHasGlobalSlots(o) {
		if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) && heap.RealmHasCanonicalGlobals(r) {
			globalRealm = r
			extra += heap.RealmCanonicalGlobalKeyCount(r)
		}
	}
	keys := cx.reserveOwnKeys(nil, o, int64(indices)+int64(extra))
	keys = cx.appendIndexKeys(keys, indices)
	keys = cx.appendElemKeys(keys, o)
	names := heap.ObjectShape(o).Keys()
	if heap.ObjectIsSparse(o) {
		sorted := true
		for j, k := range names {
			cx.pollAt(j)
			if heap.ObjectKind(k) != heap.KindString {
				continue
			}
			if i, ok := heap.ObjectArrayIndex(k); ok {
				if n := len(keys); n > 0 && keys[n-1].Idx() > i {
					sorted = false
				}
				keys = cx.appendKey(keys, heap.IndexKey(i))
			}
		}
		if !sorted {
			cx.sortIndexKeys(keys)
		}
	}
	if heap.ObjectKind(o) == heap.KindArray {
		keys = cx.appendKey(keys, heap.NamedKey(cx.Key(heap.KeyLength)))
	}
	if globalRealm != nil {
		if heap.RealmCanonicalGlobalKeyCount(globalRealm) > cap(keys)-len(keys) {
			cx.ThrowRangeError("invalid array length")
		}
		keys = heap.RealmAppendCanonicalGlobalKeys(globalRealm, keys)
	}
	for j, k := range names {
		cx.pollAt(j)
		if heap.ObjectKind(k) != heap.KindString {
			continue
		}
		if heap.ObjectIsSparse(o) {
			if _, ok := heap.ObjectKnownArrayIndex(k); ok {
				continue
			}
		}
		if globalRealm != nil && heap.RealmIsCanonicalBuiltinGlobal(globalRealm, k) {
			continue
		}
		keys = cx.appendKey(keys, heap.NamedKey(k))
	}
	for j, k := range names {
		cx.pollAt(j)
		if heap.ObjectKind(k) == heap.KindSymbol && heap.ObjectClass(k) != heap.ClassPrivateName {
			keys = cx.appendKey(keys, heap.NamedKey(k))
		}
	}
	return keys
}

// pollAt checks for an interruption at every poll.Interval-th step i of a loop, other than the
// first.
func (cx *ExecutionContext) pollAt(i int) {
	if i > 0 && i%poll.Interval == 0 {
		cx.Poll()
	}
}

// sortIndexKeys sorts the index keys keys in ascending order, checking for an interruption while
// it sorts many.
func (cx *ExecutionContext) sortIndexKeys(keys []heap.PropKey) {
	if len(keys) <= poll.Interval {
		slices.SortFunc(keys, func(a, b heap.PropKey) int {
			return cmp.Compare(a.Idx(), b.Idx())
		})
		return
	}
	// A radix sort by 16 bits at a time, which ends with the keys back in keys.
	cx.Poll()
	src, dst := keys, make([]heap.PropKey, len(keys))
	count := make([]int, 1<<16)
	for shift := 0; shift < 32; shift += 16 {
		clear(count)
		for i, k := range src {
			cx.pollAt(i)
			count[k.Idx()>>shift&0xFFFF]++
		}
		sum := 0
		for d, c := range count {
			count[d] = sum
			sum += c
		}
		for i, k := range src {
			cx.pollAt(i)
			d := k.Idx() >> shift & 0xFFFF
			dst[count[d]] = k
			count[d]++
		}
		src, dst = dst, src
	}
}

// IsExtensible implements [[IsExtensible]].
func (cx *ExecutionContext) IsExtensible(o *heap.Object) bool {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyIsExtensible(o)
	}
	return heap.ObjectIsExtensible(o)
}

// PreventExtensions implements [[PreventExtensions]].
func (cx *ExecutionContext) PreventExtensions(o *heap.Object) bool {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxyPreventExtensions(o)
	}
	if heap.ObjectClass(o) == heap.ClassTypedArray && !heap.TypedArrayIsTypedArrayFixedLength(heap.ObjectExtState(o).(*heap.TypedArray)) {
		return false
	}
	if heap.ObjectIsExtensible(o) {
		if heap.ObjectIsExotic(o) {
			cx.resolve(o)
		}
		if heap.ObjectHasGlobalSlots(o) {
			if r := heap.ObjectCreationRealm(o); r != nil && o == heap.RealmGlobal(r) {
				heap.RealmFlushPendingGlobals(r)
			}
		}
		cx.checkElemsBoxable(o)
		heap.ObjectMakeNonExtensible(o)
	}
	return true
}

// SetPrototypeOf implements [[SetPrototypeOf]].
func (cx *ExecutionContext) SetPrototypeOf(o *heap.Object, proto *heap.Object) bool {
	if heap.ObjectClass(o) == heap.ClassProxy {
		return cx.proxySetPrototypeOf(o, proto)
	}
	if heap.ObjectShape(o).Proto() == proto {
		return true
	}
	if !heap.ObjectIsExtensible(o) || heap.ObjectShape(o).Proto() == nil && o == heap.RealmIntrinsic(heap.ObjectShape(o).Realm(), heap.IntrinsicObjectPrototype) {
		return false
	}
	for i, p := int64(0), proto; p != nil; i, p = i+1, heap.ObjectShape(p).Proto() {
		cx.PollAt(i)
		if heap.ObjectClass(p) == heap.ClassProxy {
			st := heap.ObjectExtState(p).(*heap.ProxyState)
			if !st.IsGlobal() || st.Target() == nil {
				break
			}
			// Global proxies forward to the same backing global for cycle
			// detection regardless of the realm setting the prototype.
			p = st.Target()
		}
		if p == o {
			return false
		}
	}
	heap.SpaceSetProto(cx.space, o, proto)
	return true
}

// CreateDataPropertyOrThrow implements CreateDataPropertyOrThrow.
func (cx *ExecutionContext) CreateDataPropertyOrThrow(o *heap.Object, k heap.PropKey, val heap.Value) {
	if !cx.CreateDataProperty(o, k, val) {
		cx.ThrowTypeError("cannot define property '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "'")
	}
}

// CreateDataProperty implements CreateDataProperty. It reports false when the definition is refused.
func (cx *ExecutionContext) CreateDataProperty(o *heap.Object, k heap.PropKey, val heap.Value) bool {
	// An array whose index properties are all in its elements has none at the index just
	// past them.
	if k.Key() == nil && heap.ObjectKind(o) == heap.KindArray && int64(k.Idx()) == int64(heap.ObjectElemCount(o)) && !heap.ObjectIsSparse(o) && !heap.ObjectIsExotic(o) {
		// A built-in that creates an array keeps its elements dense.
		if heap.ObjectElemsOverflow(o, int64(k.Idx())+1, val.IsNumber()) {
			cx.ThrowRangeError("invalid array length")
		}
		return heap.RealmAddIndex(cx.realmPart, o, k.Idx(), val, heap.FlagsData)
	}
	return cx.defineOwnProperty(o, k, heap.DataDesc(val, heap.FlagsData))
}

// DefinePropertyOrThrow implements DefinePropertyOrThrow.
func (cx *ExecutionContext) DefinePropertyOrThrow(o *heap.Object, k heap.PropKey, d heap.PropDesc) {
	if !cx.defineOwnProperty(o, k, d) {
		cx.ThrowTypeError("cannot redefine property: " + wtf8.DisplayUTF8(cx.KeyString(k)))
	}
}

// Get implements Get.
func (cx *ExecutionContext) Get(o *heap.Object, k heap.PropKey) heap.Value {
	return cx.getProp(o, k, heap.RawObjectValue(o))
}

// GetWithReceiver implements o.[[Get]](k, receiver).
func (cx *ExecutionContext) GetWithReceiver(o *heap.Object, k heap.PropKey, receiver heap.Value) heap.Value {
	return cx.getProp(o, k, receiver)
}

// SetWithReceiver implements o.[[Set]](k, val, receiver). It reports false when the store was refused.
func (cx *ExecutionContext) SetWithReceiver(o *heap.Object, k heap.PropKey, val heap.Value, receiver heap.Value) bool {
	return cx.setProp(o, k, val, receiver)
}

// DefineOwnProperty implements [[DefineOwnProperty]]. It reports false when the definition is refused.
func (cx *ExecutionContext) DefineOwnProperty(o *heap.Object, k heap.PropKey, d heap.PropDesc) bool {
	return cx.defineOwnProperty(o, k, d)
}

// reserveOwnKeys reserves space for elements, shape keys and extra keys such as
// string indices. Holes and filtered names can make the final list shorter.
func (cx *ExecutionContext) reserveOwnKeys(keys []heap.PropKey, o *heap.Object, extra int64) []heap.PropKey {
	limit := heap.MaxValueSliceLen()
	base := int64(len(keys)) + extra
	n := base + int64(heap.ObjectElemCount(o))
	if base > limit || n > limit && heap.ObjectHasPackedElements(o) {
		cx.ThrowRangeError("invalid array length")
	}
	room := min(n+int64(heap.ObjectShape(o).Count()), limit)
	if room <= int64(cap(keys)) {
		return keys
	}
	grown := poll.MakeSlice[heap.PropKey](cx, room)[:len(keys)]
	Copy(cx, grown, keys)
	return grown
}

func (cx *ExecutionContext) appendKey(keys []heap.PropKey, k heap.PropKey) []heap.PropKey {
	if len(keys) == cap(keys) {
		keys = GrowList(cx, keys, heap.MaxValueSliceLen())
	}
	return append(keys, k)
}

// appendIndexKeys appends the keys of the indices from 0 up to n to keys, checking for an
// interruption while it appends many.
func (cx *ExecutionContext) appendIndexKeys(keys []heap.PropKey, n int) []heap.PropKey {
	for i, end := range poll.Ranges(cx, n, poll.Interval) {
		keys = heap.AppendIndexRun(keys, i, end)
	}
	return keys
}

// appendElemKeys appends the keys of the elements of o to keys, checking for an
// interruption while it appends many.
func (cx *ExecutionContext) appendElemKeys(keys []heap.PropKey, o *heap.Object) []heap.PropKey {
	if heap.ObjectElemCount(o) > cap(keys)-len(keys) {
		// Only the present elements count against the limit.
		for i := range heap.ObjectElemCount(o) {
			cx.pollAt(i)
			if heap.ObjectHasElementAt(o, uint32(i)) {
				keys = cx.appendKey(keys, heap.IndexKey(uint32(i)))
			}
		}
		return keys
	}
	for i, end := range poll.Ranges(cx, heap.ObjectElemCount(o), poll.Interval) {
		keys = heap.AppendElemRun(keys, o, i, end)
	}
	return keys
}

// EnumerableOwnKeys implements EnumerableOwnProperties with the kind key.
// It appends the keys to keys and returns the extended slice.
func (cx *ExecutionContext) EnumerableOwnKeys(o *heap.Object, keys []heap.PropKey) []heap.PropKey {
	if heap.ObjectIsExotic(o) {
		cx.resolve(o)
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	if limit := heap.MaxValueSliceLen(); int64(cap(keys)) > limit {
		if int64(len(keys)) > limit {
			cx.ThrowRangeError("invalid array length")
		}
		keys = keys[:len(keys):limit]
	}
	if !heap.ObjectIsPlainOwnKeysTarget(o) {
		own := cx.OwnKeys(o)
		reuse := len(keys) == 0
		if reuse {
			keys = own[:0]
		}
		for i, k := range own {
			cx.pollAt(i)
			if k.IsSymbol() {
				continue
			}
			if d, ok := cx.getOwnPropertyAttrs(o, k); ok && d.enumerable {
				keys = cx.appendKey(keys, k)
			}
		}
		if reuse {
			Clear(cx, own[len(keys):])
		}
		return keys
	}
	keys = cx.reserveOwnKeys(keys, o, 0)
	keys = cx.appendElemKeys(keys, o)
	if int(heap.ObjectShape(o).Count()) <= cap(keys)-len(keys) {
		return heap.ObjectShape(o).AppendEnumerableKeys(keys)
	}
	for i, k := range heap.ObjectShape(o).Keys() {
		cx.pollAt(i)
		if heap.ObjectKind(k) != heap.KindString {
			continue
		}
		key := heap.NamedKey(k)
		if d, ok := cx.getOwnPropertyAttrs(o, key); ok && d.enumerable {
			keys = cx.appendKey(keys, key)
		}
	}
	return keys
}
