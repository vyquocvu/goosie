// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

var (
	// nativeShadowRealmConstructor leads to the code that makes its function object.
	nativeShadowRealmConstructor value.Native

	nativeShadowRealmEvaluate          = engine.RegisterNative(shadowRealmEvaluate)
	nativeShadowRealmImportValueMethod = engine.RegisterNative(shadowRealmImportValueMethod)
)

func init() {
	nativeShadowRealmConstructor = engine.RegisterNative(shadowRealmConstructor)
	nativeWrappedFunction = engine.RegisterNative(wrappedFunction)
}

func initShadowRealm(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicShadowRealmPrototype, proto)
	lazyConstructor(cx, "ShadowRealm", 0, value.IntrinsicShadowRealmPrototype, nativeShadowRealmConstructor)
	method(cx, proto, "evaluate", 1, nativeShadowRealmEvaluate)
	method(cx, proto, "importValue", 2, nativeShadowRealmImportValueMethod)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("ShadowRealm"), value.FlagConfigurable)
}

func shadowRealmConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor ShadowRealm requires 'new'")
	}
	p := cx.GetPrototypeFromConstructor(nt, value.IntrinsicShadowRealmPrototype)
	r := cx.CreateShadowRealm(func(cx *engine.ExecutionContext) {
		Install(cx)
	})
	return value.ObjectValue(cx.NewShadowRealmObject(p, r))
}

func shadowRealmEvaluate(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := cx.ValidateShadowRealmObject(this)
	src := arg(args, 0)
	if !src.IsString() {
		cx.ThrowTypeError("ShadowRealm.prototype.evaluate requires a string")
	}
	return performShadowRealmEval(cx, src, r)
}

func shadowRealmImportValueMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := cx.ValidateShadowRealmObject(this)
	specifier := cx.ToString(arg(args, 0))
	exportName := arg(args, 1)
	if !exportName.IsString() {
		cx.ThrowTypeError("the export name of ShadowRealm.prototype.importValue must be a string")
	}
	return shadowRealmImportValue(cx, specifier, exportName, r)
}

// performShadowRealmEval implements PerformShadowRealmEval with the current realm as the
// caller realm.
func performShadowRealmEval(cx *engine.ExecutionContext, src value.Value, target engine.RealmRef) value.Value {
	v, ok := cx.EvalInRealm(target, src)
	if !ok {
		cx.ThrowTypeError("the evaluation in the ShadowRealm threw")
	}
	return getWrappedValue(cx, cx.RealmRef(), target, v)
}

var (
	nativeShadowRealmExportGetter   = engine.RegisterNative(shadowRealmExportGetter)
	nativeShadowRealmImportRejected = engine.RegisterNative(shadowRealmImportRejected)
)

// shadowRealmImportValue implements ShadowRealmImportValue with the current realm as the
// caller realm.
func shadowRealmImportValue(cx *engine.ExecutionContext, specifier wtf8.String, exportName value.Value, target engine.RealmRef) value.Value {
	inner := target.ImportInRealm(specifier)
	st := &shadowRealmImport{
		target:     target,
		specifier:  specifier,
		exportName: exportName,
	}
	onFulfilled := cx.NewNativeWithState("", 1, nativeShadowRealmExportGetter, st)
	onRejected := cx.NewNativeWithState("", 1, nativeShadowRealmImportRejected, st)
	c := cx.NewPromiseCapability(value.ObjectValue(cx.Intrinsic(value.IntrinsicPromise)))
	return cx.PerformPromiseThen(value.ObjectValue(inner), value.ObjectValue(onFulfilled), value.ObjectValue(onRejected), c)
}

// shadowRealmImport is the state of the functions that handle the result of an import in a
// ShadowRealm.
type shadowRealmImport struct {
	target     engine.RealmRef
	specifier  wtf8.String
	exportName value.Value
}

// shadowRealmExportGetter is the code of the ExportGetter functions. Their state is a
// *shadowRealmImport.
func shadowRealmExportGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	st := cx.ActiveNativeState().(*shadowRealmImport)
	exports := arg(args, 0).Object()
	k := cx.ToPropertyKey(st.exportName)
	if !cx.HasOwnProperty(exports, k) {
		cx.ThrowTypeError("the module '" + wtf8.DisplayUTF8(st.specifier) + "' has no export named '" + wtf8.DisplayUTF8(st.exportName.String()) + "'")
	}
	return getWrappedValue(cx, cx.RealmRef(), st.target, cx.Get(exports, k))
}

// shadowRealmImportRejected is the code of the functions that throw for a failed import. Their
// state is a *shadowRealmImport.
func shadowRealmImportRejected(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	st := cx.ActiveNativeState().(*shadowRealmImport)
	cx.ThrowTypeError("cannot import '" + wtf8.DisplayUTF8(st.specifier) + "' in the ShadowRealm")
	return value.Undefined
}

// getWrappedValue implements GetWrappedValue creating any wrapped function in dst while
// inspecting a callable value v in its source realm src.
func getWrappedValue(cx *engine.ExecutionContext, dst, src engine.RealmRef, v value.Value) value.Value {
	if v.IsString() {
		dst.Enter(func(dcx *engine.ExecutionContext) {
			v = dcx.CopyString(v)
		})
		return v
	}
	if !v.IsObject() {
		return v
	}
	if !v.IsCallable() {
		cx.ThrowTypeError("only primitives and callable objects can cross the boundary of a ShadowRealm")
	}
	var f *value.Object
	if _, ok := cx.Completion(func() {
		f = wrappedFunctionCreate(dst, src, v.Object())
	}); !ok {
		cx.ThrowTypeError("cannot wrap the function for the ShadowRealm")
	}
	return value.ObjectValue(f)
}

// nativeWrappedFunction leads to the code that makes its function objects.
var nativeWrappedFunction value.Native

// wrappedFunctionCreate implements WrappedFunctionCreate creating the wrapped function in dst
// while reading length and name from target in src.
func wrappedFunctionCreate(dst, src engine.RealmRef, target *value.Object) *value.Object {
	var length float64
	var name value.Value
	src.Enter(func(scx *engine.ExecutionContext) {
		if scx.HasOwnProperty(target, value.NamedKey(scx.Key(value.KeyLength))) {
			if l := scx.GetV(value.ObjectValue(target), scx.Key(value.KeyLength)); l.IsNumber() {
				length = math.Max(0, numconv.ToIntegerOrInfinity(l.Number()))
			}
		}
		name = scx.GetV(value.ObjectValue(target), scx.Key(value.KeyName))
	})
	var f *value.Object
	dst.Enter(func(dcx *engine.ExecutionContext) {
		f = dcx.NewNativeWithState("", 0, nativeWrappedFunction, target)
		if name.IsString() {
			name = dcx.CopyString(name)
		} else {
			name = dcx.NewString("")
		}
		dcx.Define(f, dcx.Key(value.KeyLength), value.Number(length), value.FlagConfigurable)
		dcx.Define(f, dcx.Key(value.KeyName), name, value.FlagConfigurable)
	})
	return f
}

// wrappedFunction implements OrdinaryWrappedFunctionCall.
func wrappedFunction(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	target := cx.ActiveNativeState().(*value.Object)
	caller := cx.RealmRef()
	targetRealm := cx.FunctionRealm(target)
	if int64(len(args)) > value.MaxValueSliceLen() {
		cx.ThrowRangeError("too many arguments")
	}
	wrappedArgs := engine.MakeValues(cx, int64(len(args)))
	for i, a := range args {
		cx.PollAt(int64(i))
		wrappedArgs[i] = getWrappedValue(cx, targetRealm, caller, a)
	}
	wrappedThis := getWrappedValue(cx, targetRealm, caller, this)
	var result value.Value
	if _, ok := cx.Completion(func() {
		targetRealm.Enter(func(tcx *engine.ExecutionContext) {
			result = tcx.Call(target, wrappedThis, wrappedArgs...)
		})
	}); !ok {
		cx.ThrowTypeError("the wrapped function threw")
	}
	return getWrappedValue(cx, caller, targetRealm, result)
}
