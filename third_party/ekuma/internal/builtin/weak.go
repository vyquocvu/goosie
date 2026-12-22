// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// requireHoldable throws a TypeError when v cannot be held weakly.
func requireHoldable(cx *engine.ExecutionContext, v value.Value, what string) {
	if !cx.CanBeHeldWeakly(v) {
		cx.ThrowTypeError("invalid value used " + what + ": " + cx.DisplayString(v))
	}
}

func thisWeakMap(cx *engine.ExecutionContext, this value.Value, name string) *value.WeakTable {
	t := quiet.WeakMapData(this)
	if t == nil {
		cx.ThrowTypeError("WeakMap.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return t
}

var (
	nativeWeakMapConstructor = engine.RegisterNative(weakMapConstructor)
	nativeWeakMapDelete      = engine.RegisterNativeWithKernels(weakMapDelete, engine.Kernels{
		Method1:  quiet.WeakMapDeleteKernel,
		Contract: shortContract,
	})
	nativeWeakMapGet = engine.RegisterNativeWithKernels(weakMapGet, engine.Kernels{
		Method1:  quiet.WeakMapGetKernel,
		Contract: shortContract,
	})
	nativeWeakMapHas = engine.RegisterNativeWithKernels(weakMapHas, engine.Kernels{
		Method1:  quiet.WeakMapHasKernel,
		Contract: shortContract,
	})
	nativeWeakMapSet = engine.RegisterNativeWithKernels(weakMapSet, engine.Kernels{
		Method2:  quiet.WeakMapSetKernel,
		Contract: shortContract,
	})
	nativeWeakMapGetOrInsert         = engine.RegisterNative(weakMapGetOrInsert)
	nativeWeakMapGetOrInsertComputed = engine.RegisterNative(weakMapGetOrInsertComputed)
)

func initWeakMap(cx *engine.ExecutionContext) {
	proto := cx.NewOrdinaryObject()
	cx.SetIntrinsic(value.IntrinsicWeakMapPrototype, proto)
	lazyConstructor(cx, "WeakMap", 0, value.IntrinsicWeakMapPrototype, nativeWeakMapConstructor)

	method(cx, proto, "delete", 1, nativeWeakMapDelete)
	method(cx, proto, "get", 1, nativeWeakMapGet)
	method(cx, proto, "has", 1, nativeWeakMapHas)
	set := method(cx, proto, "set", 2, nativeWeakMapSet)
	cx.SetIntrinsic(value.IntrinsicWeakMapPrototypeSet, set)
	method(cx, proto, "getOrInsert", 2, nativeWeakMapGetOrInsert)
	method(cx, proto, "getOrInsertComputed", 2, nativeWeakMapGetOrInsertComputed)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("WeakMap"), value.FlagConfigurable)
}

func weakMapConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor WeakMap requires 'new'")
	}
	m := cx.NewWeakMapObject(cx.GetPrototypeFromConstructor(nt, value.IntrinsicWeakMapPrototype))
	iterable := arg(args, 0)
	if iterable.IsNullish() {
		return value.ObjectValue(m)
	}
	adder := adderOf(cx, m, cx.Key(value.KeySet))
	var fast func(k, v value.Value)
	if adder == cx.Intrinsic(value.IntrinsicWeakMapPrototypeSet) {
		t := quiet.WeakMapData(value.ObjectValue(m))
		fast = func(k, v value.Value) {
			if !cx.CanBeHeldWeakly(k) {
				// The TypeError belongs to the native set call.
				cx.Call(adder, value.ObjectValue(m), k, v)
				return
			}
			t.Set(k, v)
		}
	}
	addEntriesFromIterable(cx, m, iterable, adder, fast)
	return value.ObjectValue(m)
}

func weakMapDelete(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "delete")
	k := arg(args, 0)
	return value.Bool(cx.CanBeHeldWeakly(k) && t.Delete(k))
}

func weakMapGet(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "get")
	k := arg(args, 0)
	if !cx.CanBeHeldWeakly(k) {
		return value.Undefined
	}
	v, _ := t.Get(k)
	return v
}

func weakMapHas(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "has")
	k := arg(args, 0)
	return value.Bool(cx.CanBeHeldWeakly(k) && t.Has(k))
}

func weakMapSet(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "set")
	k := arg(args, 0)
	requireHoldable(cx, k, "as weak map key")
	t.Set(k, arg(args, 1))
	return this
}

func weakMapGetOrInsert(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "getOrInsert")
	k, v := arg(args, 0), arg(args, 1)
	requireHoldable(cx, k, "as weak map key")
	if old, ok := t.Get(k); ok {
		return old
	}
	t.Set(k, v)
	return v
}

func weakMapGetOrInsertComputed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakMap(cx, this, "getOrInsertComputed")
	k, cb := arg(args, 0), arg(args, 1)
	requireHoldable(cx, k, "as weak map key")
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	if old, ok := t.Get(k); ok {
		return old
	}
	v := cx.Call(cb.Object(), value.Undefined, k)
	t.Set(k, v)
	return v
}

func thisWeakSet(cx *engine.ExecutionContext, this value.Value, name string) *value.WeakTable {
	t := quiet.WeakSetData(this)
	if t == nil {
		cx.ThrowTypeError("WeakSet.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return t
}

var (
	nativeWeakSetConstructor = engine.RegisterNative(weakSetConstructor)
	nativeWeakSetAdd         = engine.RegisterNativeWithKernels(weakSetAdd, engine.Kernels{
		Method1:  quiet.WeakSetAddKernel,
		Contract: shortContract,
	})
	nativeWeakSetDelete = engine.RegisterNativeWithKernels(weakSetDelete, engine.Kernels{
		Method1:  quiet.WeakSetDeleteKernel,
		Contract: shortContract,
	})
	nativeWeakSetHas = engine.RegisterNativeWithKernels(weakSetHas, engine.Kernels{
		Method1:  quiet.WeakSetHasKernel,
		Contract: shortContract,
	})
)

func initWeakSet(cx *engine.ExecutionContext) {
	proto := cx.NewOrdinaryObject()
	cx.SetIntrinsic(value.IntrinsicWeakSetPrototype, proto)
	lazyConstructor(cx, "WeakSet", 0, value.IntrinsicWeakSetPrototype, nativeWeakSetConstructor)

	add := method(cx, proto, "add", 1, nativeWeakSetAdd)
	cx.SetIntrinsic(value.IntrinsicWeakSetPrototypeAdd, add)
	method(cx, proto, "delete", 1, nativeWeakSetDelete)
	method(cx, proto, "has", 1, nativeWeakSetHas)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("WeakSet"), value.FlagConfigurable)
}

func weakSetConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor WeakSet requires 'new'")
	}
	s := cx.NewWeakSetObject(cx.GetPrototypeFromConstructor(nt, value.IntrinsicWeakSetPrototype))
	iterable := arg(args, 0)
	if iterable.IsNullish() {
		return value.ObjectValue(s)
	}
	adder := adderOf(cx, s, cx.Key(value.KeyAdd))
	original := adder == cx.Intrinsic(value.IntrinsicWeakSetPrototypeAdd)
	t := quiet.WeakSetData(value.ObjectValue(s))
	cx.Iterate(iterable, func(e value.Value) bool {
		if original && cx.CanBeHeldWeakly(e) {
			t.Set(e, value.True)
		} else {
			// This includes the TypeError of the original method.
			cx.Call(adder, value.ObjectValue(s), e)
		}
		return true
	})
	return value.ObjectValue(s)
}

func weakSetAdd(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakSet(cx, this, "add")
	v := arg(args, 0)
	requireHoldable(cx, v, "in weak set")
	t.Set(v, value.True)
	return this
}

func weakSetDelete(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakSet(cx, this, "delete")
	v := arg(args, 0)
	return value.Bool(cx.CanBeHeldWeakly(v) && t.Delete(v))
}

func weakSetHas(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisWeakSet(cx, this, "has")
	v := arg(args, 0)
	return value.Bool(cx.CanBeHeldWeakly(v) && t.Has(v))
}

var (
	nativeWeakRefConstructor = engine.RegisterNative(weakRefConstructor)
	nativeWeakRefDeref       = engine.RegisterNative(weakRefDeref)
)

func initWeakRef(cx *engine.ExecutionContext) {
	proto := cx.NewOrdinaryObject()
	cx.SetIntrinsic(value.IntrinsicWeakRefPrototype, proto)
	lazyConstructor(cx, "WeakRef", 1, value.IntrinsicWeakRefPrototype, nativeWeakRefConstructor)
	method(cx, proto, "deref", 0, nativeWeakRefDeref)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("WeakRef"), value.FlagConfigurable)
}

func weakRefConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor WeakRef requires 'new'")
	}
	target := arg(args, 0)
	requireHoldable(cx, target, "as WeakRef target")
	r := cx.NewWeakRefObject(cx.GetPrototypeFromConstructor(nt, value.IntrinsicWeakRefPrototype), target)
	o := target.Object()
	if o == nil {
		o = target.Symbol()
	}
	cx.AddToKeptObjects(o)
	return value.ObjectValue(r)
}

func weakRefDeref(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v, ok := cx.WeakRefDeref(this)
	if !ok {
		cx.ThrowTypeError("WeakRef.prototype.deref called on incompatible receiver " + cx.DisplayString(this))
	}
	return v
}

func thisFinalizationRegistry(cx *engine.ExecutionContext, this value.Value, name string) *engine.FinalizationRegistry {
	r := engine.FinalizationRegistryData(this)
	if r == nil {
		cx.ThrowTypeError("FinalizationRegistry.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return r
}

var (
	nativeFinalizationRegistryConstructor = engine.RegisterNative(finalizationRegistryConstructor)
	nativeFinalizationRegistryRegister    = engine.RegisterNative(finalizationRegistryRegister)
	nativeFinalizationRegistryUnregister  = engine.RegisterNative(finalizationRegistryUnregister)
)

func initFinalizationRegistry(cx *engine.ExecutionContext) {
	proto := cx.NewOrdinaryObject()
	cx.SetIntrinsic(value.IntrinsicFinalizationRegistryPrototype, proto)
	lazyConstructor(cx, "FinalizationRegistry", 1, value.IntrinsicFinalizationRegistryPrototype, nativeFinalizationRegistryConstructor)

	method(cx, proto, "register", 2, nativeFinalizationRegistryRegister)
	method(cx, proto, "unregister", 1, nativeFinalizationRegistryUnregister)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("FinalizationRegistry"), value.FlagConfigurable)
}

func finalizationRegistryConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor FinalizationRegistry requires 'new'")
	}
	cb := arg(args, 0)
	if !cb.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(cb) + " is not a function")
	}
	return value.ObjectValue(cx.NewFinalizationRegistryObject(cx.GetPrototypeFromConstructor(nt, value.IntrinsicFinalizationRegistryPrototype), cb.Object()))
}

func finalizationRegistryRegister(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := thisFinalizationRegistry(cx, this, "register")
	target, held, token := arg(args, 0), arg(args, 1), arg(args, 2)
	requireHoldable(cx, target, "as FinalizationRegistry target")
	if value.SameValue(cx, target, held) {
		cx.ThrowTypeError("the target and the held value of a FinalizationRegistry registration must differ")
	}
	if !cx.CanBeHeldWeakly(token) {
		if !token.IsUndefined() {
			cx.ThrowTypeError("invalid value used as unregister token: " + cx.DisplayString(token))
		}
	}
	r.Register(cx, target, held, token)
	return value.Undefined
}

func finalizationRegistryUnregister(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := thisFinalizationRegistry(cx, this, "unregister")
	token := arg(args, 0)
	requireHoldable(cx, token, "as unregister token")
	return value.Bool(r.Unregister(cx, token))
}
