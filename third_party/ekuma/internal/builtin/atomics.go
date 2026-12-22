// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	rtvalue "github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// The engine makes the accesses to a shared data block atomic, as other agents may access it.

// validateIntegerTypedArray implements ValidateIntegerTypedArray, with the access mode write when write is set,
// and returns the typed array and its length.
func validateIntegerTypedArray(cx *engine.ExecutionContext, v rtvalue.Value, waitable, write bool, what string) (*rtvalue.TypedArray, int) {
	_, t, n := validateTypedArrayAccess(cx, v, write, "Atomics."+what)
	typ := t.ElementType()
	if waitable {
		if typ != element.Int32 && typ != element.BigInt64 {
			cx.ThrowTypeError("Atomics." + what + ": the typed array must be an Int32Array or a BigInt64Array")
		}
	} else if !typ.IsInteger() {
		cx.ThrowTypeError("Atomics." + what + ": the typed array must be an integer typed array")
	}
	return t, n
}

// validateAtomicAccess implements ValidateAtomicAccess and returns the element index.
func validateAtomicAccess(cx *engine.ExecutionContext, n int, index rtvalue.Value) int {
	i := toIndex(cx, index)
	if i >= int64(n) {
		cx.ThrowRangeError("invalid atomic access index")
	}
	return int(i)
}

// revalidateAtomicAccess implements RevalidateAtomicAccess for the element i.
func revalidateAtomicAccess(cx *engine.ExecutionContext, t *rtvalue.TypedArray, i int) {
	n, ok := t.Length()
	if !ok {
		cx.ThrowTypeError("the typed array is detached or out of bounds")
	}
	if i >= n {
		cx.ThrowRangeError("invalid atomic access index")
	}
}

// toAtomicValue converts v as the Atomics functions do for an element of the type typ.
func toAtomicValue(cx *engine.ExecutionContext, typ element.Type, v rtvalue.Value) rtvalue.Value {
	if typ.IsBigInt() {
		return cx.ToBigInt(v)
	}
	return rtvalue.Number(cx.ToIntegerOrInfinity(v))
}

// doWait implements DoWait.
func doWait(cx *engine.ExecutionContext, async bool, args []rtvalue.Value) rtvalue.Value {
	what := "wait"
	if async {
		what = "waitAsync"
	}
	t, n := validateIntegerTypedArray(cx, arg(args, 0), true, false, what)
	if !t.ArrayBuffer().IsShared() {
		cx.ThrowTypeError("Atomics." + what + ": the typed array must be backed by a SharedArrayBuffer")
	}
	i := validateAtomicAccess(cx, n, arg(args, 1))
	typ := t.ElementType()
	var v rtvalue.Value
	if typ.IsBigInt() {
		v = cx.ToBigInt(arg(args, 2))
	} else {
		v = rtvalue.Number(float64(cx.ToInt32(arg(args, 2))))
	}
	q := cx.ToNumber(arg(args, 3))
	timeout := math.Inf(1)
	if !math.IsNaN(q) {
		timeout = max(q, 0)
	}
	if !async && !cx.AgentCanSuspend() {
		cx.ThrowTypeError("Atomics.wait cannot be called in this context")
	}
	revalidateAtomicAccess(cx, t, i)
	r, isPromise := cx.Wait(t, i, rtvalue.ElementBits(typ, v), timeout, async)
	if !async {
		return r
	}
	return waitResult(cx, isPromise, r)
}

// waitResult returns the result object of Atomics.waitAsync.
func waitResult(cx *engine.ExecutionContext, async bool, value rtvalue.Value) rtvalue.Value {
	o := cx.NewObjectFromProperties(
		[]rtvalue.PropKey{rtvalue.NamedKey(cx.Intern("async")), rtvalue.NamedKey(cx.Key(rtvalue.KeyValue))},
		[]rtvalue.Value{rtvalue.Bool(async), value},
	)
	return rtvalue.ObjectValue(o)
}

var (
	nativeAtomicsCompareExchange = engine.RegisterNative(atomicsCompareExchange)
	nativeAtomicsIsLockFree      = engine.RegisterNative(atomicsIsLockFree)
	nativeAtomicsLoad            = engine.RegisterNative(atomicsLoad)
	nativeAtomicsStore           = engine.RegisterNative(atomicsStore)
	nativeAtomicsWait            = engine.RegisterNative(atomicsWait)
	nativeAtomicsWaitAsync       = engine.RegisterNative(atomicsWaitAsync)
	nativeAtomicsNotify          = engine.RegisterNative(atomicsNotify)
	nativeAtomicsPause           = engine.RegisterNative(atomicsPause)
)

func initAtomics(cx *engine.ExecutionContext) {
	atomics := cx.NewLazyObject(cx.Intrinsic(rtvalue.IntrinsicObjectPrototype), initAtomicsProperties)
	cx.FillBuiltinGlobal("Atomics", rtvalue.ObjectValue(atomics))
}

func initAtomicsProperties(cx *engine.ExecutionContext, atomics *rtvalue.Object) {
	cx.Define(atomics, cx.WellKnownSymbol(rtvalue.SymbolToStringTag), cx.SharedString("Atomics"), rtvalue.FlagConfigurable)

	method(cx, atomics, "add", 3, nativeAtomicsAdd)
	method(cx, atomics, "and", 3, nativeAtomicsAnd)
	method(cx, atomics, "exchange", 3, nativeAtomicsExchange)
	method(cx, atomics, "or", 3, nativeAtomicsOr)
	method(cx, atomics, "sub", 3, nativeAtomicsSub)
	method(cx, atomics, "xor", 3, nativeAtomicsXor)

	method(cx, atomics, "compareExchange", 4, nativeAtomicsCompareExchange)
	method(cx, atomics, "isLockFree", 1, nativeAtomicsIsLockFree)
	method(cx, atomics, "load", 2, nativeAtomicsLoad)
	method(cx, atomics, "store", 3, nativeAtomicsStore)
	method(cx, atomics, "wait", 4, nativeAtomicsWait)
	method(cx, atomics, "waitAsync", 4, nativeAtomicsWaitAsync)
	method(cx, atomics, "notify", 3, nativeAtomicsNotify)
	method(cx, atomics, "pause", 0, nativeAtomicsPause)
}

var (
	nativeAtomicsAdd      = engine.RegisterNative(atomicsReadModifyWriteNative("add", rtvalue.AtomicAdd))
	nativeAtomicsAnd      = engine.RegisterNative(atomicsReadModifyWriteNative("and", rtvalue.AtomicAnd))
	nativeAtomicsExchange = engine.RegisterNative(atomicsReadModifyWriteNative("exchange", rtvalue.AtomicExchange))
	nativeAtomicsOr       = engine.RegisterNative(atomicsReadModifyWriteNative("or", rtvalue.AtomicOr))
	nativeAtomicsSub      = engine.RegisterNative(atomicsReadModifyWriteNative("sub", rtvalue.AtomicSub))
	nativeAtomicsXor      = engine.RegisterNative(atomicsReadModifyWriteNative("xor", rtvalue.AtomicXor))
)

// atomicsReadModifyWriteNative returns the function name of Atomics, which implements
// AtomicReadModifyWrite with op on the encodings of the elements.
//
//go:noinline
func atomicsReadModifyWriteNative(name string, op rtvalue.AtomicOp) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
		t, n := validateIntegerTypedArray(cx, arg(args, 0), false, true, name)
		i := validateAtomicAccess(cx, n, arg(args, 1))
		typ := t.ElementType()
		v := toAtomicValue(cx, typ, arg(args, 2))
		revalidateAtomicAccess(cx, t, i)
		return cx.ElementValue(typ, t.AtomicReadModifyWrite(i, op, rtvalue.ElementBits(typ, v), 0))
	}
}

func atomicsCompareExchange(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	t, n := validateIntegerTypedArray(cx, arg(args, 0), false, true, "compareExchange")
	i := validateAtomicAccess(cx, n, arg(args, 1))
	typ := t.ElementType()
	expected := toAtomicValue(cx, typ, arg(args, 2))
	replacement := toAtomicValue(cx, typ, arg(args, 3))
	revalidateAtomicAccess(cx, t, i)
	old := t.AtomicReadModifyWrite(i, rtvalue.AtomicCompareExchange, rtvalue.ElementBits(typ, expected), rtvalue.ElementBits(typ, replacement))
	return cx.ElementValue(typ, old)
}

func atomicsIsLockFree(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	switch cx.ToIntegerOrInfinity(arg(args, 0)) {
	case 1, 2, 4, 8:
		return rtvalue.True
	}
	return rtvalue.False
}

func atomicsLoad(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	t, n := validateIntegerTypedArray(cx, arg(args, 0), false, false, "load")
	i := validateAtomicAccess(cx, n, arg(args, 1))
	revalidateAtomicAccess(cx, t, i)
	return cx.ElementValue(t.ElementType(), t.AtomicLoad(i))
}

func atomicsStore(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	t, n := validateIntegerTypedArray(cx, arg(args, 0), false, true, "store")
	i := validateAtomicAccess(cx, n, arg(args, 1))
	typ := t.ElementType()
	v := toAtomicValue(cx, typ, arg(args, 2))
	revalidateAtomicAccess(cx, t, i)
	t.AtomicStore(i, rtvalue.ElementBits(typ, v))
	return v
}

func atomicsWait(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	return doWait(cx, false, args)
}

func atomicsWaitAsync(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	return doWait(cx, true, args)
}

func atomicsNotify(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	t, n := validateIntegerTypedArray(cx, arg(args, 0), true, false, "notify")
	i := validateAtomicAccess(cx, n, arg(args, 1))
	c := math.Inf(1)
	if v := arg(args, 2); !v.IsUndefined() {
		c = max(cx.ToIntegerOrInfinity(v), 0)
	}
	b := t.ArrayBuffer()
	if !b.IsShared() {
		return rtvalue.Number(0)
	}
	byteIndex := t.ByteOffset() + i*t.ElementType().Size()
	return rtvalue.Number(float64(cx.NotifyWaiters(b, byteIndex, c)))
}

func atomicsPause(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	return rtvalue.Undefined
}
