// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package builtin installs the standard ECMAScript built-in objects in each realm.
package builtin

import (
	"math"
	"sync/atomic"

	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// arg returns the argument i, or undefined when it was not passed.
func arg(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undefined
}

// shortContract is the contract of the kernels that run in a short time.
var shortContract = engine.ShortcutContract{
	Frame: engine.FrameUnobservable,
	Pace:  engine.PaceShort,
}

// polledContract is the contract of the kernels that check for an interruption as they run.
var polledContract = engine.ShortcutContract{
	Frame: engine.FrameUnobservable,
	Pace:  engine.PacePolled,
}

// method defines the non-enumerable function name on o.
func method(cx *engine.ExecutionContext, o *value.Object, name wtf8.String, length int, f value.Native) *value.Object {
	fn := cx.NewNative(name, length, f)
	cx.Define(o, cx.InternUnpolled(name), value.ObjectValue(fn), value.FlagsHidden)
	return fn
}

// methodWithState is [method] for a function whose internal slots are state.
func methodWithState(cx *engine.ExecutionContext, o *value.Object, name wtf8.String, length int, f value.Native, state any) *value.Object {
	fn := cx.NewNativeWithState(name, length, f, state)
	cx.Define(o, cx.InternUnpolled(name), value.ObjectValue(fn), value.FlagsHidden)
	return fn
}

// symMethod defines the non-enumerable function under the symbol key on o.
func symMethod(cx *engine.ExecutionContext, o *value.Object, key *value.Object, name wtf8.String, length int, f value.Native) *value.Object {
	fn := cx.NewNative(name, length, f)
	cx.Define(o, key, value.ObjectValue(fn), value.FlagsHidden)
	return fn
}

// getter defines the accessor property key on o with the getter f, named "get " + name, and
// returns the getter.
func getter(cx *engine.ExecutionContext, o *value.Object, key *value.Object, name wtf8.String, f value.Native) *value.Object {
	return getterWithState(cx, o, key, name, f, nil)
}

// getterWithState is [getter] for a getter whose internal slots are state.
func getterWithState(cx *engine.ExecutionContext, o *value.Object, key *value.Object, name wtf8.String, f value.Native, state any) *value.Object {
	g := cx.NewNativeWithState("get "+name, 0, f, state)
	cx.DefineAccessor(o, key, g, nil, value.FlagConfigurable)
	return g
}

// constant defines the property name of o that cannot be changed.
func constant(cx *engine.ExecutionContext, o *value.Object, name wtf8.String, v value.Value) {
	cx.Define(o, cx.InternUnpolled(name), v, 0)
}

// constructor creates the constructor function name with the intrinsic prototype protoID,
// and defines it as a global.
func constructor(cx *engine.ExecutionContext, name wtf8.String, length int, protoID value.Intrinsic, f value.Native) *value.Object {
	c := newConstructor(cx, name, length, protoID, f)
	cx.Define(cx.GlobalObject().Object(), cx.InternUnpolled(name), value.ObjectValue(c), value.FlagsHidden)
	return c
}

// lazyConstructor creates the constructor function name with the intrinsic prototype protoID,
// and installs it in the reserved global property if still pending.
func lazyConstructor(cx *engine.ExecutionContext, name wtf8.String, length int, protoID value.Intrinsic, f value.Native) *value.Object {
	c := newConstructor(cx, name, length, protoID, f)
	cx.FillBuiltinGlobal(name, value.ObjectValue(c))
	return c
}

// lazyConstructorWithState is [lazyConstructor] for a constructor whose internal slots are state.
func lazyConstructorWithState(cx *engine.ExecutionContext, name wtf8.String, length int, protoID value.Intrinsic, f value.Native, state any) *value.Object {
	c := cx.NewNativeConstructorWithState(name, length, f, state)
	cx.DefineConstructorPrototype(c, protoID)
	cx.Define(cx.Intrinsic(protoID), cx.Key(value.KeyConstructor), value.ObjectValue(c), value.FlagsHidden)
	cx.FillBuiltinGlobal(name, value.ObjectValue(c))
	return c
}

// lazyConstructorWithProtoAndState is [lazyConstructorWithState] for a constructor whose prototype
// is proto.
func lazyConstructorWithProtoAndState(cx *engine.ExecutionContext, proto *value.Object, name wtf8.String, length int, protoID value.Intrinsic, f value.Native, state any) *value.Object {
	c := cx.NewNativeConstructorWithProtoAndState(proto, name, length, f, state)
	cx.DefineConstructorPrototype(c, protoID)
	cx.Define(cx.Intrinsic(protoID), cx.Key(value.KeyConstructor), value.ObjectValue(c), value.FlagsHidden)
	cx.FillBuiltinGlobal(name, value.ObjectValue(c))
	return c
}

// lazyGlobalMethod creates the native function name and installs it in the reserved global
// property if still pending.
func lazyGlobalMethod(cx *engine.ExecutionContext, name wtf8.String, length int, f value.Native) *value.Object {
	fn := cx.NewNative(name, length, f)
	cx.FillBuiltinGlobal(name, value.ObjectValue(fn))
	return fn
}

func newConstructor(cx *engine.ExecutionContext, name wtf8.String, length int, protoID value.Intrinsic, f value.Native) *value.Object {
	c := cx.NewNativeConstructor(name, length, f)
	cx.DefineConstructorPrototype(c, protoID)
	cx.Define(cx.Intrinsic(protoID), cx.Key(value.KeyConstructor), value.ObjectValue(c), value.FlagsHidden)
	return c
}

// thisObject returns this as an object, or throws a TypeError naming the method.
func thisObject(cx *engine.ExecutionContext, this value.Value, what string) *value.Object {
	if !this.IsObject() {
		cx.ThrowTypeError(what + " called on non-object")
	}
	return this.Object()
}

// setterThatIgnoresPrototypeProperties implements SetterThatIgnoresPrototypeProperties:
// it sets the property key of this to v unless this is home. what names the setter in errors.
func setterThatIgnoresPrototypeProperties(cx *engine.ExecutionContext, this value.Value, home *value.Object, key value.PropKey, v value.Value, what string) {
	if !this.IsObject() {
		cx.ThrowTypeError(what + " called on non-object")
	}
	o := this.Object()
	if o == home {
		cx.ThrowTypeError("cannot assign to read only property '" + wtf8.DisplayUTF8(cx.KeyString(key)) + "'")
	}
	if _, ok := cx.GetOwnProperty(o, key); !ok {
		cx.CreateDataPropertyOrThrow(o, key, v)
		return
	}
	cx.Set(o, key, v)
}

// IntlHooks provides the ECMA-402 built-in methods and namespace initializer.
type IntlHooks struct {
	InitNamespace            func(*engine.ExecutionContext)
	NumberToLocaleString     value.Native
	BigIntToLocaleString     value.Native
	ArrayToLocaleString      value.Native
	TypedArrayToLocaleString value.Native
	DateToLocaleString       value.Native
	DateToLocaleDateString   value.Native
	DateToLocaleTimeString   value.Native
	DateTimeZoneName         func(cx *engine.ExecutionContext, tz datetime.TimeZone, t int64, offset datetime.MinuteOffset) string
	InitStringLocale         func(*engine.ExecutionContext, *value.Object, *value.Object, *value.Object)
	InitTemporalLocale       func(*engine.ExecutionContext, *value.Object)
}

var intlHooks atomic.Pointer[IntlHooks]

// SetIntlHooks registers the ECMA-402 hooks used when built-in families initialize.
// It must be called before any VM is created, typically from an init function.
func SetIntlHooks(h IntlHooks) {
	intlHooks.Store(&h)
	quiet.SetDateTimeZoneNameHook(h.DateTimeZoneName != nil)
}

func currentIntlHooks() IntlHooks {
	if p := intlHooks.Load(); p != nil {
		return *p
	}
	return IntlHooks{}
}

func intlHooksOf(cx *engine.ExecutionContext) IntlHooks {
	if h, ok := cx.IntlHooks().(IntlHooks); ok {
		return h
	}
	return currentIntlHooks()
}

var nativeThrowRestrictedProperty = engine.RegisterNative(throwRestrictedProperty)

func initThrowTypeError(cx *engine.ExecutionContext) {
	throwTypeError := cx.NewNative("", 0, nativeThrowRestrictedProperty)
	if !cx.Quiet().SealOrFreezePlain(throwTypeError, true) {
		panic("builtin: cannot freeze %ThrowTypeError%")
	}
	cx.SetIntrinsic(value.IntrinsicThrowTypeError, throwTypeError)
}

func initFamily(cx *engine.ExecutionContext, f value.BuiltinFamily) {
	switch f {
	case value.FamilyObject:
		initObject(cx)
	case value.FamilyFunction:
		initFunction(cx)
	case value.FamilyThrowTypeError:
		initThrowTypeError(cx)
	case value.FamilyError:
		initError(cx)
	case value.FamilyArray:
		initArray(cx)
	case value.FamilyString:
		initString(cx)
	case value.FamilyRegExp:
		initRegExp(cx)
	case value.FamilyNumber:
		initNumber(cx)
	case value.FamilyBoolean:
		initBoolean(cx)
	case value.FamilySymbol:
		initSymbol(cx)
	case value.FamilyBigInt:
		initBigInt(cx)
	case value.FamilyMath:
		initMath(cx)
	case value.FamilyIterators:
		initIterators(cx)
		initIteratorHelpers(cx)
	case value.FamilyJSON:
		initJSON(cx)
	case value.FamilyReflect:
		initReflect(cx)
	case value.FamilyProxy:
		initProxy(cx)
	case value.FamilyMap:
		initMap(cx)
	case value.FamilySet:
		initSet(cx)
	case value.FamilyWeakMap:
		initWeakMap(cx)
	case value.FamilyWeakSet:
		initWeakSet(cx)
	case value.FamilyWeakRef:
		initWeakRef(cx)
	case value.FamilyFinalizationRegistry:
		initFinalizationRegistry(cx)
	case value.FamilyDate:
		initDate(cx)
	case value.FamilyTemporal:
		initTemporal(cx)
	case value.FamilyShadowRealm:
		initShadowRealm(cx)
	case value.FamilyAbstractModuleSource:
		initAbstractModuleSource(cx)
	case value.FamilyPromise:
		initPromise(cx)
	case value.FamilyAsync:
		initAsync(cx)
	case value.FamilyDisposableStacks:
		initDisposableStacks(cx)
	case value.FamilyBinary:
		initBinary(cx)
	case value.FamilyAtomics:
		initAtomics(cx)
	case value.FamilyParseFunctions:
		initParseFunctions(cx)
	case value.FamilyGlobalFunctions:
		initGlobalFunctions(cx)
	case value.FamilyIntl:
		if h := intlHooksOf(cx); h.InitNamespace != nil {
			h.InitNamespace(cx)
		}
	}
}

// Install creates the standard built-in objects of the realm of cx.
func Install(cx *engine.ExecutionContext) {
	if cx.IntlHooks() == nil {
		cx.SetIntlHooks(currentIntlHooks())
	}
	cx.SetBuiltinInitializer(initFamily)
	cx.SetJSONParser(parseJSONText)

	objectProto := cx.Intrinsic(value.IntrinsicObjectPrototype)
	cx.SetIntrinsic(value.IntrinsicNumberPrototype, cx.NewNumberObject(0, objectProto))
	cx.MarkCorePrototypesLazy()
	cx.EnableLazyGlobals(intlHooksOf(cx).InitNamespace != nil)
}

func throwRestrictedProperty(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cx.ThrowTypeError("'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them")
	return value.Undefined
}

// objectPrototypeToString implements Object.prototype.toString for the value v, which is neither undefined nor null.
func objectPrototypeToString(cx *engine.ExecutionContext, v value.Value) value.Value {
	if !v.IsObject() {
		// A wrapper object from ToObject is observable only by code that the lookup of
		// @@toStringTag runs.
		if t, ok := cx.Quiet().GetVWithoutCall(v, cx.WellKnownSymbol(value.SymbolToStringTag)); ok {
			if t.IsString() {
				return cx.ObjectTagString(t.String())
			}
			return cx.ObjectTagString(primitiveTag(v))
		}
	}
	return objectToString(cx, cx.ToObject(v))
}

// primitiveTag returns the builtinTag of Object.prototype.toString for the object that
// ToObject makes of the primitive v.
func primitiveTag(v value.Value) wtf8.String {
	switch {
	case v.IsString():
		return "String"
	case v.IsNumber():
		return "Number"
	case v.IsBool():
		return "Boolean"
	}
	return "Object"
}

// objectToString implements Object.prototype.toString for the object o.
func objectToString(cx *engine.ExecutionContext, o *value.Object) value.Value {
	tag := cx.BuiltinTag(o)
	if t := cx.GetV(value.ObjectValue(o), cx.WellKnownSymbol(value.SymbolToStringTag)); t.IsString() {
		tag = t.String()
	}
	return cx.ObjectTagString(tag)
}

// setIntegrity implements SetIntegrityLevel. frozen selects frozen over sealed.
func setIntegrity(cx *engine.ExecutionContext, o *value.Object, frozen bool) {
	if cx.Quiet().SealOrFreezePlain(o, frozen) {
		return
	}
	if !cx.PreventExtensions(o) {
		cx.ThrowTypeError("cannot prevent extensions")
	}
	var pacer poll.Pacer
	for _, k := range cx.OwnKeys(o) {
		pacer.Step(cx)
		var d value.PropDesc
		d.SetConfigurable(false)
		if frozen {
			cur, ok := cx.GetOwnProperty(o, k)
			if !ok {
				continue
			}
			if !cur.IsAccessor() {
				d.SetWritable(false)
			}
		}
		cx.DefinePropertyOrThrow(o, k, d)
	}
}

// testIntegrity implements TestIntegrityLevel.
func testIntegrity(cx *engine.ExecutionContext, o *value.Object, frozen bool) bool {
	if cx.IsExtensible(o) {
		return false
	}
	var pacer poll.Pacer
	for _, k := range cx.OwnKeys(o) {
		pacer.Step(cx)
		d, ok := cx.GetOwnProperty(o, k)
		if !ok {
			continue
		}
		if d.Configurable() {
			return false
		}
		if frozen && !d.IsAccessor() && d.Writable() {
			return false
		}
	}
	return true
}

// enumerableOwn returns the values of the enumerable own string-keyed properties of o, or their
// key-value pairs when entries is set.
func enumerableOwn(cx *engine.ExecutionContext, o *value.Object, entries bool) []value.Value {
	if out, ok := cx.Quiet().PlainEnumerableOwn(o, entries); ok {
		return out
	}
	ks := cx.OwnKeys(o)
	out := engine.MakeValuesInitialCap(int64(len(ks)))
	var pacer poll.Pacer
	for _, k := range ks {
		pacer.Step(cx)
		if k.IsSymbol() {
			continue
		}
		d, ok := cx.GetOwnProperty(o, k)
		if !ok || !d.Enumerable() {
			continue
		}
		v := cx.Get(o, k)
		if entries {
			v = value.ObjectValue(cx.NewArrayPair(cx.KeyValue(k), v))
		}
		out = cx.AppendListValue(out, v)
	}
	return out
}

func objectDefineProperties(cx *engine.ExecutionContext, o *value.Object, props value.Value) {
	src := cx.ToObject(props)
	type entry struct {
		k value.PropKey
		d value.PropDesc
	}
	ks := cx.OwnKeys(src)
	limit := value.ListLimit[entry]()
	list := make([]entry, 0, engine.InitialArrayLikeCap(min(int64(len(ks)), limit)))
	for _, k := range ks {
		cx.PollStep()
		d, ok := cx.GetOwnProperty(src, k)
		if !ok || !d.Enumerable() {
			continue
		}
		desc := cx.ToPropertyDescriptor(cx.Get(src, k))
		if len(list) == cap(list) {
			list = engine.GrowList(cx, list, limit)
		}
		list = append(list, entry{
			k: k,
			d: desc,
		})
	}
	for _, e := range list {
		cx.PollStep()
		cx.DefinePropertyOrThrow(o, e.k, e.d)
	}
}

var (
	nativeObjectConstructor    = engine.RegisterNative(objectConstructor)
	nativeObjectHasOwnProperty = engine.RegisterNativeWithKernels(objectHasOwnProperty, engine.Kernels{
		Method1:  quiet.ObjectHasOwnPropertyKernel,
		Contract: shortContract,
	})
	nativeObjectIsPrototypeOf             = engine.RegisterNative(objectIsPrototypeOf)
	nativeObjectPropertyIsEnumerable      = engine.RegisterNative(objectPropertyIsEnumerable)
	nativeObjectToStringMethod            = engine.RegisterNative(objectToStringMethod)
	nativeObjectToLocaleString            = engine.RegisterNative(objectToLocaleString)
	nativeObjectValueOf                   = engine.RegisterNative(objectValueOf)
	nativeObjectProtoGetter               = engine.RegisterNative(objectProtoGetter)
	nativeObjectProtoSetter               = engine.RegisterNative(objectProtoSetter)
	nativeObjectDefineGetter              = engine.RegisterNative(objectDefineGetter)
	nativeObjectDefineSetter              = engine.RegisterNative(objectDefineSetter)
	nativeObjectLookupGetter              = engine.RegisterNative(objectLookupGetter)
	nativeObjectLookupSetter              = engine.RegisterNative(objectLookupSetter)
	nativeObjectGetPrototypeOf            = engine.RegisterNative(objectGetPrototypeOf)
	nativeObjectSetPrototypeOf            = engine.RegisterNative(objectSetPrototypeOf)
	nativeObjectCreate                    = engine.RegisterNative(objectCreate)
	nativeObjectDefineProperty            = engine.RegisterNative(objectDefineProperty)
	nativeObjectDefinePropertiesMethod    = engine.RegisterNative(objectDefinePropertiesMethod)
	nativeObjectGetOwnPropertyDescriptor  = engine.RegisterNative(objectGetOwnPropertyDescriptor)
	nativeObjectGetOwnPropertyDescriptors = engine.RegisterNative(objectGetOwnPropertyDescriptors)
	nativeObjectGetOwnPropertyNames       = engine.RegisterNative(objectGetOwnPropertyNames)
	nativeObjectGetOwnPropertySymbols     = engine.RegisterNative(objectGetOwnPropertySymbols)
	nativeObjectKeys                      = engine.RegisterNative(objectKeys)
	nativeObjectValues                    = engine.RegisterNative(objectValues)
	nativeObjectEntries                   = engine.RegisterNative(objectEntries)
	nativeObjectAssign                    = engine.RegisterNative(objectAssign)
	nativeObjectFreeze                    = engine.RegisterNative(objectFreeze)
	nativeObjectSeal                      = engine.RegisterNative(objectSeal)
	nativeObjectPreventExtensions         = engine.RegisterNative(objectPreventExtensions)
	nativeObjectIsFrozen                  = engine.RegisterNative(objectIsFrozen)
	nativeObjectIsSealed                  = engine.RegisterNative(objectIsSealed)
	nativeObjectIsExtensible              = engine.RegisterNative(objectIsExtensible)
	nativeObjectIs                        = engine.RegisterNative(objectIs)
	nativeObjectFromEntries               = engine.RegisterNative(objectFromEntries)
	nativeObjectHasOwn                    = engine.RegisterNative(objectHasOwn)
)

func initObject(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicObjectPrototype)
	ctor := lazyConstructor(cx, "Object", 1, value.IntrinsicObjectPrototype, nativeObjectConstructor)
	cx.SetIntrinsic(value.IntrinsicObject, ctor)

	method(cx, proto, "hasOwnProperty", 1, nativeObjectHasOwnProperty)
	method(cx, proto, "isPrototypeOf", 1, nativeObjectIsPrototypeOf)
	method(cx, proto, "propertyIsEnumerable", 1, nativeObjectPropertyIsEnumerable)
	method(cx, proto, "toString", 0, nativeObjectToStringMethod)
	method(cx, proto, "toLocaleString", 0, nativeObjectToLocaleString)
	method(cx, proto, "valueOf", 0, nativeObjectValueOf)
	protoKey := cx.InternUnpolled("__proto__")
	cx.DefineAccessor(proto, protoKey,
		cx.NewNative("get __proto__", 0, nativeObjectProtoGetter),
		cx.NewNative("set __proto__", 1, nativeObjectProtoSetter),
		value.FlagConfigurable)

	method(cx, proto, "__defineGetter__", 2, nativeObjectDefineGetter)
	method(cx, proto, "__defineSetter__", 2, nativeObjectDefineSetter)
	method(cx, proto, "__lookupGetter__", 1, nativeObjectLookupGetter)
	method(cx, proto, "__lookupSetter__", 1, nativeObjectLookupSetter)

	method(cx, ctor, "getPrototypeOf", 1, nativeObjectGetPrototypeOf)
	method(cx, ctor, "setPrototypeOf", 2, nativeObjectSetPrototypeOf)
	method(cx, ctor, "create", 2, nativeObjectCreate)
	method(cx, ctor, "defineProperty", 3, nativeObjectDefineProperty)
	method(cx, ctor, "defineProperties", 2, nativeObjectDefinePropertiesMethod)
	method(cx, ctor, "getOwnPropertyDescriptor", 2, nativeObjectGetOwnPropertyDescriptor)
	method(cx, ctor, "getOwnPropertyDescriptors", 1, nativeObjectGetOwnPropertyDescriptors)
	method(cx, ctor, "getOwnPropertyNames", 1, nativeObjectGetOwnPropertyNames)
	method(cx, ctor, "getOwnPropertySymbols", 1, nativeObjectGetOwnPropertySymbols)
	method(cx, ctor, "keys", 1, nativeObjectKeys)
	method(cx, ctor, "values", 1, nativeObjectValues)
	method(cx, ctor, "entries", 1, nativeObjectEntries)
	method(cx, ctor, "assign", 2, nativeObjectAssign)
	method(cx, ctor, "freeze", 1, nativeObjectFreeze)
	method(cx, ctor, "seal", 1, nativeObjectSeal)
	method(cx, ctor, "preventExtensions", 1, nativeObjectPreventExtensions)
	method(cx, ctor, "isFrozen", 1, nativeObjectIsFrozen)
	method(cx, ctor, "isSealed", 1, nativeObjectIsSealed)
	method(cx, ctor, "isExtensible", 1, nativeObjectIsExtensible)
	method(cx, ctor, "is", 2, nativeObjectIs)
	method(cx, ctor, "fromEntries", 1, nativeObjectFromEntries)
	method(cx, ctor, "hasOwn", 2, nativeObjectHasOwn)
	method(cx, ctor, "groupBy", 2, nativeObjectGroupBy)
}

func objectConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if nt := cx.GetNewTarget(); nt != nil && nt != cx.Intrinsic(value.IntrinsicObject) {
		return value.ObjectValue(cx.NewInstance(cx.GetPrototypeFromConstructor(nt, value.IntrinsicObjectPrototype)))
	}
	v := arg(args, 0)
	if v.IsNullish() {
		return value.ObjectValue(cx.NewOrdinaryObject())
	}
	return value.ObjectValue(cx.ToObject(v))
}

func objectHasOwnProperty(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	k := cx.QueryKey(arg(args, 0))
	return value.Bool(cx.QueryOwnProperty(cx.ToObject(this), k))
}

func objectIsPrototypeOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v := arg(args, 0)
	if !v.IsObject() {
		return value.False
	}
	o := cx.ToObject(this)
	for i, p := int64(0), cx.ProtoOf(v.Object()); p != nil; i, p = i+1, cx.ProtoOf(p) {
		cx.PollAt(i)
		if p == o {
			return value.True
		}
	}
	return value.False
}

func objectPropertyIsEnumerable(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	k := cx.ToPropertyKey(arg(args, 0))
	d, ok := cx.GetOwnProperty(cx.ToObject(this), k)
	return value.Bool(ok && d.Enumerable())
}

func objectToStringMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	switch {
	case this.IsUndefined():
		return cx.ObjectTagString("Undefined")
	case this.IsNull():
		return cx.ObjectTagString("Null")
	}
	return objectPrototypeToString(cx, this)
}

func objectToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.CallValue(cx.GetV(this, cx.Key(value.KeyToString)), this)
}

func objectValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.ToObject(this))
}

func objectProtoGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if p := cx.ProtoOf(cx.ToObject(this)); p != nil {
		return value.ObjectValue(p)
	}
	return value.Null
}

func objectProtoSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cx.RequireObjectCoercible(this, "Object.prototype.__proto__")
	p := arg(args, 0)
	if !this.IsObject() || !(p.IsObject() || p.IsNull()) {
		return value.Undefined
	}
	var po *value.Object
	if p.IsObject() {
		po = p.Object()
	}
	if !cx.SetPrototypeOf(this.Object(), po) {
		cx.ThrowTypeError("cannot set prototype")
	}
	return value.Undefined
}

func objectDefineGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return objectDefineAccessor(cx, this, args, "__defineGetter__", false)
}

func objectDefineSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return objectDefineAccessor(cx, this, args, "__defineSetter__", true)
}

// objectDefineAccessor implements the method name of Object.prototype, which defines a setter
// with setter and a getter otherwise.
func objectDefineAccessor(cx *engine.ExecutionContext, this value.Value, args []value.Value, name string, setter bool) value.Value {
	o := cx.ToObject(this)
	f := arg(args, 1)
	if !f.IsCallable() {
		cx.ThrowTypeError("Object.prototype." + name + ": expecting function")
	}
	var d value.PropDesc
	d.SetEnumerable(true)
	d.SetConfigurable(true)
	if setter {
		d.SetSetter(f.Object())
	} else {
		d.SetGetter(f.Object())
	}
	cx.DefinePropertyOrThrow(o, cx.ToPropertyKey(arg(args, 0)), d)
	return value.Undefined
}

func objectLookupGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return objectLookupAccessor(cx, this, args, false)
}

func objectLookupSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return objectLookupAccessor(cx, this, args, true)
}

// objectLookupAccessor implements the methods of Object.prototype that return the setter of a
// property with setter and its getter otherwise.
func objectLookupAccessor(cx *engine.ExecutionContext, this value.Value, args []value.Value, setter bool) value.Value {
	o := cx.ToObject(this)
	k := cx.ToPropertyKey(arg(args, 0))
	for i := int64(0); o != nil; i, o = i+1, cx.ProtoOf(o) {
		cx.PollAt(i)
		d, ok := cx.GetOwnProperty(o, k)
		if !ok {
			continue
		}
		f := d.Getter()
		if setter {
			f = d.Setter()
		}
		if !d.IsAccessor() || f == nil {
			return value.Undefined
		}
		return value.ObjectValue(f)
	}
	return value.Undefined
}

func objectGetPrototypeOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if p := cx.ProtoOf(cx.ToObject(arg(args, 0))); p != nil {
		return value.ObjectValue(p)
	}
	return value.Null
}

func objectSetPrototypeOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, p := arg(args, 0), arg(args, 1)
	cx.RequireObjectCoercible(o, "Object.setPrototypeOf")
	if !p.IsObject() && !p.IsNull() {
		cx.ThrowTypeError("object prototype may only be an Object or null: " + cx.DisplayString(p))
	}
	if !o.IsObject() {
		return o
	}
	var po *value.Object
	if p.IsObject() {
		po = p.Object()
	}
	if !cx.SetPrototypeOf(o.Object(), po) {
		cx.ThrowTypeError("cannot set prototype")
	}
	return o
}

func objectCreate(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	p := arg(args, 0)
	if !p.IsObject() && !p.IsNull() {
		cx.ThrowTypeError("object prototype may only be an Object or null: " + cx.DisplayString(p))
	}
	var po *value.Object
	if p.IsObject() {
		po = p.Object()
	}
	o := cx.NewObject(po)
	if props := arg(args, 1); !props.IsUndefined() {
		objectDefineProperties(cx, o, props)
	}
	return value.ObjectValue(o)
}

func objectDefineProperty(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := arg(args, 0)
	if !o.IsObject() {
		cx.ThrowTypeError("Object.defineProperty called on non-object")
	}
	k := cx.ToPropertyKey(arg(args, 1))
	cx.DefinePropertyOrThrow(o.Object(), k, cx.ToPropertyDescriptor(arg(args, 2)))
	return o
}

func objectDefinePropertiesMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := arg(args, 0)
	if !o.IsObject() {
		cx.ThrowTypeError("Object.defineProperties called on non-object")
	}
	objectDefineProperties(cx, o.Object(), arg(args, 1))
	return o
}

func objectGetOwnPropertyDescriptor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(arg(args, 0))
	d, ok := cx.GetOwnProperty(o, cx.ToPropertyKey(arg(args, 1)))
	if !ok {
		return value.Undefined
	}
	return cx.FromPropertyDescriptor(d)
}

func objectGetOwnPropertyDescriptors(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(arg(args, 0))
	out := cx.NewOrdinaryObject()
	var pacer poll.Pacer
	for _, k := range cx.OwnKeys(o) {
		pacer.Step(cx)
		if d, ok := cx.GetOwnProperty(o, k); ok {
			cx.CreateDataPropertyOrThrow(out, k, cx.FromPropertyDescriptor(d))
		}
	}
	return value.ObjectValue(out)
}

func objectGetOwnPropertyNames(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(arg(args, 0))
	ks := cx.OwnKeys(o)
	out := engine.MakeValuesInitialCap(int64(len(ks)))
	var pacer poll.Pacer
	for _, k := range ks {
		pacer.Step(cx)
		if !k.IsSymbol() {
			out = cx.AppendListValue(out, cx.KeyValue(k))
		}
	}
	return value.ObjectValue(cx.NewArray(out))
}

func objectGetOwnPropertySymbols(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	var out []value.Value
	var pacer poll.Pacer
	for _, k := range cx.OwnKeys(cx.ToObject(arg(args, 0))) {
		pacer.Step(cx)
		if k.IsSymbol() {
			out = cx.AppendListValue(out, cx.KeyValue(k))
		}
	}
	return value.ObjectValue(cx.NewArray(out))
}

func objectKeys(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(arg(args, 0))
	return keyArray(cx, cx.EnumerableOwnKeys(o, nil))
}

func keyArray(cx *engine.ExecutionContext, ks []value.PropKey) value.Value {
	out := engine.MakeValues(cx, int64(len(ks)))
	var pacer poll.Pacer
	for i, k := range ks {
		pacer.Step(cx)
		out[i] = cx.KeyValue(k)
	}
	return value.ObjectValue(cx.NewArray(out))
}

func objectValues(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.NewArray(enumerableOwn(cx, cx.ToObject(arg(args, 0)), false)))
}

func objectEntries(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.NewArray(enumerableOwn(cx, cx.ToObject(arg(args, 0)), true)))
}

func objectAssign(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	to := cx.ToObject(arg(args, 0))
	for i, src := range args[min(1, len(args)):] {
		cx.PollAt(int64(i))
		if src.IsNullish() {
			continue
		}
		from := cx.ToObject(src)
		if cx.Quiet().AssignDataProperties(to, from) {
			continue
		}
		// Reading the keys of a source can look at many elements that are not present.
		cx.Poll()
		for _, k := range cx.OwnKeys(from) {
			cx.PollStep()
			d, ok := cx.GetOwnProperty(from, k)
			if !ok || !d.Enumerable() {
				continue
			}
			cx.Set(to, k, cx.Get(from, k))
		}
	}
	return value.ObjectValue(to)
}

func objectFreeze(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if o := arg(args, 0); o.IsObject() {
		setIntegrity(cx, o.Object(), true)
	}
	return arg(args, 0)
}

func objectSeal(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if o := arg(args, 0); o.IsObject() {
		setIntegrity(cx, o.Object(), false)
	}
	return arg(args, 0)
}

func objectPreventExtensions(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if o := arg(args, 0); o.IsObject() {
		if !cx.PreventExtensions(o.Object()) {
			cx.ThrowTypeError("cannot prevent extensions")
		}
	}
	return arg(args, 0)
}

func objectIsFrozen(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := arg(args, 0)
	return value.Bool(!o.IsObject() || testIntegrity(cx, o.Object(), true))
}

func objectIsSealed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := arg(args, 0)
	return value.Bool(!o.IsObject() || testIntegrity(cx, o.Object(), false))
}

func objectIsExtensible(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := arg(args, 0)
	return value.Bool(o.IsObject() && cx.IsExtensible(o.Object()))
}

func objectIs(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(value.SameValue(cx, arg(args, 0), arg(args, 1)))
}

func objectFromEntries(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.NewOrdinaryObject()
	cx.Iterate(arg(args, 0), func(e value.Value) bool {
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
		cx.CreateDataPropertyOrThrow(o, cx.ToPropertyKey(k), v)
		return true
	})
	return value.ObjectValue(o)
}

func objectHasOwn(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(arg(args, 0))
	return value.Bool(cx.QueryOwnProperty(o, cx.QueryKey(arg(args, 1))))
}

// listFromArrayLike implements CreateListFromArrayLike.
func listFromArrayLike(cx *engine.ExecutionContext, v value.Value) []value.Value {
	if list, ok := cx.CallElementList(v); ok {
		return list
	}
	return readArrayLike(cx, v)
}

func readArrayLike(cx *engine.ExecutionContext, v value.Value) []value.Value {
	if v.IsNullish() {
		return nil
	}
	if !v.IsObject() {
		cx.ThrowTypeError("CreateListFromArrayLike called on non-object")
	}
	n := numconv.ToLength(cx.ToNumber(cx.GetV(v, cx.Key(value.KeyLength))))
	list := engine.MakeValuesInitialCap(n)
	for i := range n {
		cx.PollStep()
		if i >= engine.MaxCallArgs {
			cx.ThrowRangeError("too many arguments")
		}
		list = cx.AppendListValue(list, cx.Index(v, uint32(i)))
	}
	return list
}

var (
	nativeFunctionConstructor     = engine.RegisterNative(functionConstructor)
	nativeFunctionCall            = engine.RegisterNative(functionCall)
	nativeFunctionApply           = engine.RegisterNative(functionApply)
	nativeFunctionBind            = engine.RegisterNative(functionBind)
	nativeFunctionToString        = engine.RegisterNative(functionToString)
	nativeFunctionHasInstance     = engine.RegisterNative(functionHasInstance)
	nativeFunctionCallerGetter    = engine.RegisterNative(functionCallerGetter)
	nativeFunctionArgumentsGetter = engine.RegisterNative(functionArgumentsGetter)
)

func initFunction(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicFunctionPrototype)
	ctor := lazyConstructor(cx, "Function", 1, value.IntrinsicFunctionPrototype, nativeFunctionConstructor)
	cx.SetIntrinsic(value.IntrinsicFunction, ctor)

	call := method(cx, proto, "call", 1, nativeFunctionCall)
	cx.SetIntrinsic(value.IntrinsicFunctionPrototypeCall, call)
	// The interpreter calls the targets of call and apply directly where it can, so every call
	// of them is invisible to stack traces and to the caller of the functions they call.
	cx.SetFrameless(call)
	apply := method(cx, proto, "apply", 2, nativeFunctionApply)
	cx.SetIntrinsic(value.IntrinsicFunctionPrototypeApply, apply)
	cx.SetFrameless(apply)
	method(cx, proto, "bind", 1, nativeFunctionBind)
	method(cx, proto, "toString", 0, nativeFunctionToString)
	hasInstance := cx.NewNative("[Symbol.hasInstance]", 1, nativeFunctionHasInstance)
	cx.SetIntrinsic(value.IntrinsicFunctionPrototypeHasInstance, hasInstance)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolHasInstance), value.ObjectValue(hasInstance), 0)
	// Function.prototype[Symbol.metadata] of the decorator metadata proposal.
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolMetadata), value.Null, 0)

	// AddRestrictedFunctionProperties
	throwTypeError := cx.Intrinsic(value.IntrinsicThrowTypeError)
	cx.DefineAccessor(proto, cx.InternUnpolled("caller"), throwTypeError, throwTypeError, value.FlagConfigurable)
	cx.DefineAccessor(proto, cx.InternUnpolled("arguments"), throwTypeError, throwTypeError, value.FlagConfigurable)

	// The getters of the own caller and arguments properties of non-strict functions.
	cx.SetIntrinsic(value.IntrinsicFunctionCallerGetter, cx.NewNative("get caller", 0, nativeFunctionCallerGetter))
	cx.SetIntrinsic(value.IntrinsicFunctionArgumentsGetter, cx.NewNative("get arguments", 0, nativeFunctionArgumentsGetter))
}

func functionConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.CreateDynamicFunction(engine.NormalFunction, args)
}

func functionCall(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() {
		cx.ThrowTypeError("Function.prototype.call called on a value that is not a function")
	}
	return cx.Call(this.Object(), arg(args, 0), args[min(1, len(args)):]...)
}

func functionApply(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() {
		cx.ThrowTypeError("Function.prototype.apply called on a value that is not a function")
	}
	f, thisArg, array := this.Object(), arg(args, 0), arg(args, 1)
	if result, ok := cx.CallWithArray(f, thisArg, array); ok {
		return result
	}
	return cx.Call(f, thisArg, readArrayLike(cx, array)...)
}

func functionBind(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() {
		cx.ThrowTypeError("bind must be called on a function")
	}
	target := this.Object()
	b := cx.BoundFunctionCreate(target, arg(args, 0), args[min(1, len(args)):])
	copyNameAndLength(cx, b, target, "bound ", max(0, len(args)-1))
	return value.ObjectValue(b)
}

func functionToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() {
		cx.ThrowTypeError("Function.prototype.toString requires that 'this' be a Function")
	}
	src, backingLen := engine.FunctionSourceText(cx, this.Object())
	checkStringLength(cx, len(src))
	return cx.NewStringBacked(src, backingLen)
}

func functionHasInstance(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(cx.OrdinaryHasInstance(this, arg(args, 0)))
}

func functionCallerGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.FunctionCaller(this)
}

func functionArgumentsGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.FunctionArguments(this)
}

// copyNameAndLength implements CopyNameAndLength.
func copyNameAndLength(cx *engine.ExecutionContext, f, target *value.Object, prefix wtf8.String, argCount int) {
	length := 0.0
	if cx.HasOwnProperty(target, value.NamedKey(cx.Key(value.KeyLength))) {
		if l := cx.GetV(value.ObjectValue(target), cx.Key(value.KeyLength)); l.IsNumber() {
			length = math.Max(0, numconv.ToIntegerOrInfinity(l.Number())-float64(argCount))
		}
	}
	name := cx.NewString(prefix)
	if n := cx.GetV(value.ObjectValue(target), cx.Key(value.KeyName)); n.IsString() {
		// Concatenating the values keeps a chain of bound functions linear in its length.
		name = cx.Concat(name, n)
	}
	cx.Define(f, cx.Key(value.KeyLength), value.Number(length), value.FlagConfigurable)
	cx.Define(f, cx.Key(value.KeyName), name, value.FlagConfigurable)
}

var (
	nativeErrorConstructor = engine.RegisterNative(errorConstructor)
	nativeErrorIsError     = engine.RegisterNative(errorIsError)
	nativeErrorStackGetter = engine.RegisterNative(errorStackGetter)
	nativeErrorStackSetter = engine.RegisterNative(errorStackSetter)
	nativeErrorToString    = engine.RegisterNative(errorToString)
)

func initError(cx *engine.ExecutionContext) {
	errorProto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicErrorPrototype, errorProto)
	names := [engine.ErrorKindCount]string{
		engine.ErrorKindError:      "Error",
		engine.ErrorKindType:       "TypeError",
		engine.ErrorKindRange:      "RangeError",
		engine.ErrorKindReference:  "ReferenceError",
		engine.ErrorKindSyntax:     "SyntaxError",
		engine.ErrorKindEval:       "EvalError",
		engine.ErrorKindURI:        "URIError",
		engine.ErrorKindAggregate:  "AggregateError",
		engine.ErrorKindSuppressed: "SuppressedError",
	}
	var base *value.Object
	for kind, name := range names {
		kind := engine.ErrorKind(kind)
		protoID := engine.ErrorPrototypeIntrinsic(kind)
		proto := errorProto
		if kind != engine.ErrorKindError {
			proto = cx.NewObject(errorProto)
			cx.SetIntrinsic(protoID, proto)
		}
		length := 1
		switch kind {
		case engine.ErrorKindAggregate:
			length = 2
		case engine.ErrorKindSuppressed:
			length = 3
		}
		var ctor *value.Object
		if kind == engine.ErrorKindError {
			ctor = lazyConstructorWithState(cx, wtf8.String(name), length, protoID, nativeErrorConstructor, kind)
			base = ctor
		} else {
			ctor = lazyConstructorWithProtoAndState(cx, base, wtf8.String(name), length, protoID, nativeErrorConstructor, kind)
		}
		cx.Define(proto, cx.Key(value.KeyName), cx.SharedString(wtf8.String(name)), value.FlagsHidden)
		cx.Define(proto, cx.Key(value.KeyMessage), cx.SharedString(""), value.FlagsHidden)
	}
	method(cx, base, "isError", 1, nativeErrorIsError)
	cx.DefineAccessor(errorProto, cx.Key(value.KeyStack),
		cx.NewNative("get stack", 0, nativeErrorStackGetter),
		cx.NewNative("set stack", 1, nativeErrorStackSetter),
		value.FlagConfigurable)
	method(cx, errorProto, "toString", 0, nativeErrorToString)
}

// errorConstructor is the constructor of the built-in Error types. Its state is an engine.ErrorKind.
func errorConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	kind := cx.ActiveNativeState().(engine.ErrorKind)
	nt := cx.GetNewTarget()
	e := cx.NewErrorObject(cx.GetPrototypeFromConstructor(nt, engine.ErrorPrototypeIntrinsic(kind)))
	msgArg, optArg := arg(args, 0), arg(args, 1)
	switch kind {
	case engine.ErrorKindAggregate:
		msgArg, optArg = arg(args, 1), arg(args, 2)
	case engine.ErrorKindSuppressed:
		msgArg, optArg = arg(args, 2), value.Undefined
	}
	var msgVal value.Value
	if !msgArg.IsUndefined() {
		msgVal = cx.CopyString(cx.ToStringValue(msgArg))
		cx.Define(e, cx.Key(value.KeyMessage), msgVal, value.FlagsHidden)
	}
	if optArg.IsObject() && cx.HasProperty(optArg.Object(), value.NamedKey(cx.Key(value.KeyCause))) {
		cx.Define(e, cx.Key(value.KeyCause), cx.GetV(optArg, cx.Key(value.KeyCause)), value.FlagsHidden)
	}
	if kind == engine.ErrorKindAggregate {
		var errs []value.Value
		cx.Iterate(arg(args, 0), func(v value.Value) bool {
			errs = cx.AppendListValue(errs, v)
			return true
		})
		cx.Define(e, cx.Key(value.KeyErrors), value.ObjectValue(cx.NewArray(errs)), value.FlagsHidden)
	}
	if kind == engine.ErrorKindSuppressed {
		cx.Define(e, cx.Key(value.KeyError), arg(args, 0), value.FlagsHidden)
		cx.Define(e, cx.Key(value.KeySuppressed), arg(args, 1), value.FlagsHidden)
	}
	cx.RecordStack(e, msgVal, nt)
	return value.ObjectValue(e)
}

func errorIsError(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(value.IsError(arg(args, 0)))
}

func errorStackGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsObject() {
		cx.ThrowTypeError("Error.prototype.stack getter called on non-object")
	}
	if s, ok := cx.ErrorStack(this); ok {
		return cx.NewString(s)
	}
	return value.Undefined
}

func errorStackSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	setterThatIgnoresPrototypeProperties(cx, this, cx.Intrinsic(value.IntrinsicErrorPrototype), value.NamedKey(cx.Key(value.KeyStack)), arg(args, 0), "Error.prototype.stack setter")
	return value.Undefined
}

func errorToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := thisObject(cx, this, "Error.prototype.toString")
	var nameVal value.Value
	name := wtf8.String("Error")
	if n := cx.GetV(value.ObjectValue(o), cx.Key(value.KeyName)); !n.IsUndefined() {
		nameVal = cx.CopyString(cx.ToStringValue(n))
		name = nameVal.String()
	}
	var msgVal value.Value
	var msg wtf8.String
	if m := cx.GetV(value.ObjectValue(o), cx.Key(value.KeyMessage)); !m.IsUndefined() {
		msgVal = cx.CopyString(cx.ToStringValue(m))
		msg = msgVal.String()
	}
	switch {
	case name == "":
		if msgVal.IsString() {
			return msgVal
		}
		return cx.NewString("")
	case msg == "":
		if nameVal.IsString() {
			return nameVal
		}
		return cx.NewString(name)
	}
	if len(name) > limits.MaxStringLength-2 || len(msg) > limits.MaxStringLength-2-len(name) {
		cx.ThrowRangeError("invalid string length")
	}
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	n := len(name) + len(msg) + 2
	if n > poll.Chunk {
		cx.Poll()
	}
	b.Grow(n)
	b.TryWriteString(cx, name)
	b.TryWriteString(cx, ": ")
	b.TryWriteString(cx, msg)
	return cx.NewBuilderString(&b.Builder)
}

var (
	nativeGlobalParseFloat = engine.RegisterNative(globalParseFloat)
	nativeGlobalParseInt   = engine.RegisterNative(globalParseInt)
)

// initParseFunctions creates the functions parseFloat and parseInt shared by globalThis and Number.
func initParseFunctions(cx *engine.ExecutionContext) {
	parseFloat := cx.NewNative("parseFloat", 1, nativeGlobalParseFloat)
	parseInt := cx.NewNative("parseInt", 2, nativeGlobalParseInt)
	cx.SetIntrinsic(value.IntrinsicParseFloat, parseFloat)
	cx.SetIntrinsic(value.IntrinsicParseInt, parseInt)
	cx.FillBuiltinGlobal("parseFloat", value.ObjectValue(parseFloat))
	cx.FillBuiltinGlobal("parseInt", value.ObjectValue(parseInt))
}

func globalParseFloat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(numconv.ParseFloat(cx, cx.ToString(arg(args, 0))))
}

func globalParseInt(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := cx.ToString(arg(args, 0))
	return value.Number(numconv.ParseInt(cx, s, int(cx.ToInt32(arg(args, 1)))))
}

var (
	nativeGlobalEval     = engine.RegisterNative(globalEval)
	nativeGlobalIsNaN    = engine.RegisterNative(globalIsNaN)
	nativeGlobalIsFinite = engine.RegisterNative(globalIsFinite)
)

// initGlobalFunctions defines the function properties of the global object.
func initGlobalFunctions(cx *engine.ExecutionContext) {
	eval := lazyGlobalMethod(cx, "eval", 1, nativeGlobalEval)
	cx.SetIntrinsic(value.IntrinsicEval, eval)
	lazyGlobalMethod(cx, "isNaN", 1, nativeGlobalIsNaN)
	lazyGlobalMethod(cx, "isFinite", 1, nativeGlobalIsFinite)
	initURIFunctions(cx)
}

func globalEval(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.PerformEval(arg(args, 0))
}

func globalIsNaN(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := cx.ToNumber(arg(args, 0))
	return value.Bool(n != n)
}

func globalIsFinite(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := cx.ToNumber(arg(args, 0))
	return value.Bool(n == n && !math.IsInf(n, 0))
}
