// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func isIntegralNumber(v value.Value) bool {
	return v.IsNumber() && v.Number() == math.Trunc(v.Number()) && !math.IsInf(v.Number(), 0)
}

func thisNumber(cx *engine.ExecutionContext, this value.Value, what string) float64 {
	if this.IsNumber() {
		return this.Number()
	}
	return thisNumberObject(cx, this, what)
}

// thisNumberObject is thisNumber for a receiver that is not a number.
func thisNumberObject(cx *engine.ExecutionContext, this value.Value, what string) float64 {
	n, ok := value.ThisNumberValue(this)
	if !ok {
		cx.ThrowTypeError("Number.prototype." + what + " requires that 'this' be a Number")
	}
	return n
}

func requireThisBoolean(cx *engine.ExecutionContext, ok bool, what string) {
	if !ok {
		cx.ThrowTypeError("Boolean.prototype." + what + " requires that 'this' be a Boolean")
	}
}

var (
	nativeNumberConstructor   = engine.RegisterNative(numberConstructor)
	nativeNumberIsInteger     = engine.RegisterNative(numberIsInteger)
	nativeNumberIsSafeInteger = engine.RegisterNative(numberIsSafeInteger)
	nativeNumberIsFinite      = engine.RegisterNative(numberIsFinite)
	nativeNumberIsNaN         = engine.RegisterNative(numberIsNaN)
	nativeNumberValueOf       = engine.RegisterNative(numberValueOf)
	nativeNumberToString      = engine.RegisterNativeWithKernels(numberToString, engine.Kernels{
		Method0:  quiet.NumberToStringKernel0,
		Method1:  quiet.NumberToStringKernel1,
		Contract: shortContract,
	})
	nativeNumberToLocaleString = engine.RegisterNative(numberToLocaleString)
	nativeNumberToFixed        = engine.RegisterNativeWithKernels(numberToFixed, engine.Kernels{
		Method0:  quiet.NumberToFixedKernel0,
		Method1:  quiet.NumberToFixedKernel1,
		Contract: shortContract,
	})
	nativeNumberToPrecision = engine.RegisterNativeWithKernels(numberToPrecision, engine.Kernels{
		Method0:  quiet.NumberToStringKernel0,
		Method1:  quiet.NumberToPrecisionKernel1,
		Contract: shortContract,
	})
	nativeNumberToExponential = engine.RegisterNativeWithKernels(numberToExponential, engine.Kernels{
		Method0:  quiet.NumberToExponentialKernel0,
		Method1:  quiet.NumberToExponentialKernel1,
		Contract: shortContract,
	})
	nativeBooleanConstructor = engine.RegisterNative(booleanConstructor)
	nativeBooleanValueOf     = engine.RegisterNative(booleanValueOf)
	nativeBooleanToString    = engine.RegisterNative(booleanToString)
)

// initNumber defines Number.
func initNumber(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicNumberPrototype)
	ctor := lazyConstructor(cx, "Number", 1, value.IntrinsicNumberPrototype, nativeNumberConstructor)
	constant(cx, ctor, "MAX_SAFE_INTEGER", value.Number(numconv.MaxSafeInteger))
	constant(cx, ctor, "MIN_SAFE_INTEGER", value.Number(-numconv.MaxSafeInteger))
	constant(cx, ctor, "MAX_VALUE", value.Number(math.MaxFloat64))
	constant(cx, ctor, "MIN_VALUE", value.Number(math.SmallestNonzeroFloat64))
	constant(cx, ctor, "EPSILON", value.Number(math.Nextafter(1, 2)-1))
	constant(cx, ctor, "POSITIVE_INFINITY", value.Number(math.Inf(1)))
	constant(cx, ctor, "NEGATIVE_INFINITY", value.Number(math.Inf(-1)))
	constant(cx, ctor, "NaN", value.Number(math.NaN()))
	method(cx, ctor, "isInteger", 1, nativeNumberIsInteger)
	method(cx, ctor, "isSafeInteger", 1, nativeNumberIsSafeInteger)
	method(cx, ctor, "isFinite", 1, nativeNumberIsFinite)
	method(cx, ctor, "isNaN", 1, nativeNumberIsNaN)
	cx.Define(ctor, cx.InternUnpolled("parseFloat"), value.ObjectValue(cx.Intrinsic(value.IntrinsicParseFloat)), value.FlagsHidden)
	cx.Define(ctor, cx.InternUnpolled("parseInt"), value.ObjectValue(cx.Intrinsic(value.IntrinsicParseInt)), value.FlagsHidden)

	method(cx, proto, "valueOf", 0, nativeNumberValueOf)
	cx.SetIntrinsic(value.IntrinsicNumberPrototypeToString, method(cx, proto, "toString", 1, nativeNumberToString))
	toLocaleString := nativeNumberToLocaleString
	if h := intlHooksOf(cx); h.NumberToLocaleString != (value.Native{}) {
		toLocaleString = h.NumberToLocaleString
	}
	method(cx, proto, "toLocaleString", 0, toLocaleString)
	method(cx, proto, "toFixed", 1, nativeNumberToFixed)
	method(cx, proto, "toPrecision", 1, nativeNumberToPrecision)
	method(cx, proto, "toExponential", 1, nativeNumberToExponential)
}

func initBoolean(cx *engine.ExecutionContext) {
	bproto := cx.NewBooleanObject(false, cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicBooleanPrototype, bproto)
	lazyConstructor(cx, "Boolean", 1, value.IntrinsicBooleanPrototype, nativeBooleanConstructor)
	method(cx, bproto, "valueOf", 0, nativeBooleanValueOf)
	method(cx, bproto, "toString", 0, nativeBooleanToString)
}

func numberConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := 0.0
	if len(args) > 0 {
		v := cx.ToNumeric(args[0])
		if v.IsNumber() {
			n = v.Number()
		} else if i, ok := v.BigInt64(); ok {
			n = float64(i)
		} else if b := v.BigInt(); b.BitLen() > 1024 {
			n = math.Inf(b.Sign())
		} else {
			n, _ = new(big.Float).SetInt(b).Float64()
		}
	}
	if nt := cx.GetNewTarget(); nt != nil {
		return value.ObjectValue(cx.NewNumberObject(n, cx.GetPrototypeFromConstructor(nt, value.IntrinsicNumberPrototype)))
	}
	return value.Number(n)
}

func numberIsInteger(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(isIntegralNumber(arg(args, 0)))
}

func numberIsSafeInteger(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v := arg(args, 0)
	return value.Bool(isIntegralNumber(v) && math.Abs(v.Number()) <= numconv.MaxSafeInteger)
}

func numberIsFinite(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v := arg(args, 0)
	return value.Bool(v.IsNumber() && v.Number() == v.Number() && !math.IsInf(v.Number(), 0))
}

func numberIsNaN(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v := arg(args, 0)
	return value.Bool(v.IsNumber() && v.Number() != v.Number())
}

func numberValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(thisNumber(cx, this, "valueOf"))
}

func numberToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := thisNumber(cx, this, "toString")
	radix := 10.0
	if r := arg(args, 0); !r.IsUndefined() {
		radix = cx.ToIntegerOrInfinity(r)
	}
	if radix < 2 || radix > 36 {
		cx.ThrowRangeError("toString() radix must be between 2 and 36")
	}
	if radix == 10 {
		return cx.ToStringValue(value.Number(n))
	}
	return cx.NewString(numconv.NumberToRadixString(n, int(radix)))
}

func numberToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.ToStringValue(value.Number(thisNumber(cx, this, "toLocaleString")))
}

func numberToFixed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := thisNumber(cx, this, "toFixed")
	d := cx.ToIntegerOrInfinity(arg(args, 0))
	if d < 0 || d > 100 {
		cx.ThrowRangeError("toFixed() digits argument must be between 0 and 100")
	}
	if n != n || math.IsInf(n, 0) || math.Abs(n) >= 1e21 {
		return cx.ToStringValue(value.Number(n))
	}
	var buf [numconv.NumberFormatBufSize]byte
	return cx.NewASCIIStringBytes(numconv.AppendFixed(buf[:0], n, int(d)))
}

func numberToPrecision(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := thisNumber(cx, this, "toPrecision")
	if arg(args, 0).IsUndefined() {
		return cx.ToStringValue(value.Number(n))
	}
	p := cx.ToIntegerOrInfinity(args[0])
	if n != n || math.IsInf(n, 0) {
		return cx.ToStringValue(value.Number(n))
	}
	if p < 1 || p > 100 {
		cx.ThrowRangeError("toPrecision() argument must be between 1 and 100")
	}
	var buf [numconv.NumberFormatBufSize]byte
	return cx.NewASCIIStringBytes(numconv.AppendPrecision(buf[:0], n, int(p)))
}

func numberToExponential(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	n := thisNumber(cx, this, "toExponential")
	d := cx.ToIntegerOrInfinity(arg(args, 0))
	if n != n || math.IsInf(n, 0) {
		return cx.ToStringValue(value.Number(n))
	}
	if d < 0 || d > 100 {
		cx.ThrowRangeError("toExponential() argument must be between 0 and 100")
	}
	var buf [numconv.NumberFormatBufSize]byte
	if arg(args, 0).IsUndefined() {
		return cx.NewASCIIStringBytes(numconv.AppendExponentialAuto(buf[:0], n))
	}
	return cx.NewASCIIStringBytes(numconv.AppendExponential(buf[:0], n, int(d)))
}

func booleanConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	b := value.ToBoolean(arg(args, 0))
	if nt := cx.GetNewTarget(); nt != nil {
		return value.ObjectValue(cx.NewBooleanObject(b, cx.GetPrototypeFromConstructor(nt, value.IntrinsicBooleanPrototype)))
	}
	return value.Bool(b)
}

func booleanValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	b, ok := value.ThisBooleanValue(this)
	requireThisBoolean(cx, ok, "valueOf")
	return value.Bool(b)
}

func booleanToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	b, ok := value.ThisBooleanValue(this)
	requireThisBoolean(cx, ok, "toString")
	if b {
		return cx.NewString("true")
	}
	return cx.NewString("false")
}

func requireThisSymbol(cx *engine.ExecutionContext, ok bool, what string) {
	if !ok {
		cx.ThrowTypeError("Symbol.prototype." + what + " requires that 'this' be a Symbol")
	}
}

var (
	nativeSymbolConstructor = engine.RegisterNative(symbolConstructor)
	nativeSymbolFor         = engine.RegisterNative(symbolFor)
	nativeSymbolKeyFor      = engine.RegisterNative(symbolKeyFor)
	nativeSymbolToString    = engine.RegisterNative(symbolToString)
	nativeSymbolValueOf     = engine.RegisterNative(symbolValueOf)
	nativeSymbolDescription = engine.RegisterNative(symbolDescription)
	nativeSymbolToPrimitive = engine.RegisterNative(symbolToPrimitive)
)

func initSymbol(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicSymbolPrototype, proto)
	ctor := lazyConstructor(cx, "Symbol", 0, value.IntrinsicSymbolPrototype, nativeSymbolConstructor)
	for sym, name := range [...]string{
		value.SymbolIterator: "iterator", value.SymbolAsyncIterator: "asyncIterator", value.SymbolHasInstance: "hasInstance",
		value.SymbolToPrimitive: "toPrimitive", value.SymbolToStringTag: "toStringTag", value.SymbolSpecies: "species",
		value.SymbolIsConcatSpreadable: "isConcatSpreadable", value.SymbolUnscopables: "unscopables",
		value.SymbolMatch: "match", value.SymbolMatchAll: "matchAll", value.SymbolReplace: "replace",
		value.SymbolSearch: "search", value.SymbolSplit: "split",
		value.SymbolDispose: "dispose", value.SymbolAsyncDispose: "asyncDispose",
		value.SymbolMetadata: "metadata",
	} {
		constant(cx, ctor, wtf8.String(name), value.ObjectValue(cx.WellKnownSymbol(value.WellKnownSymbol(sym))))
	}
	method(cx, ctor, "for", 1, nativeSymbolFor)
	method(cx, ctor, "keyFor", 1, nativeSymbolKeyFor)
	method(cx, proto, "toString", 0, nativeSymbolToString)
	method(cx, proto, "valueOf", 0, nativeSymbolValueOf)
	getter(cx, proto, cx.InternUnpolled("description"), "description", nativeSymbolDescription)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Symbol"), value.FlagConfigurable)
	fn := cx.NewNative("[Symbol.toPrimitive]", 1, nativeSymbolToPrimitive)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToPrimitive), value.ObjectValue(fn), value.FlagConfigurable)
}

func symbolConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if cx.GetNewTarget() != nil {
		cx.ThrowTypeError("Symbol is not a constructor")
	}
	d := arg(args, 0)
	if d.IsUndefined() {
		return value.ObjectValue(cx.NewSymbol("", false))
	}
	return value.ObjectValue(cx.NewSymbol(cx.ToString(d), true))
}

func symbolFor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.RegisteredSymbol(cx.ToString(arg(args, 0))))
}

func symbolKeyFor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := arg(args, 0)
	if !s.IsSymbol() {
		cx.ThrowTypeError(cx.DisplayString(s) + " is not a symbol")
	}
	key, ok := cx.KeyForSymbol(s.Symbol())
	if !ok {
		return value.Undefined
	}
	return cx.NewString(key)
}

func symbolToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s, ok := value.ThisSymbolValue(this)
	requireThisSymbol(cx, ok, "toString")
	desc, _ := value.SymbolDescription(s)
	return cx.NewString(cx.AffixString("Symbol(", desc, ")"))
}

func symbolValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s, ok := value.ThisSymbolValue(this)
	requireThisSymbol(cx, ok, "valueOf")
	return value.ObjectValue(s)
}

func symbolDescription(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s, ok := value.ThisSymbolValue(this)
	requireThisSymbol(cx, ok, "description")
	desc, ok := value.SymbolDescription(s)
	if !ok {
		return value.Undefined
	}
	return cx.NewString(desc)
}

func symbolToPrimitive(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s, ok := value.ThisSymbolValue(this)
	requireThisSymbol(cx, ok, "[Symbol.toPrimitive]")
	return value.ObjectValue(s)
}

var (
	nativeMathRandom = engine.RegisterNative(mathRandom)
	nativeMathMax    = engine.RegisterNativeWithKernels(mathMax, engine.Kernels{
		Number2:  mathMaxKernel,
		Contract: shortContract,
	})
	nativeMathMin = engine.RegisterNativeWithKernels(mathMin, engine.Kernels{
		Number2:  mathMinKernel,
		Contract: shortContract,
	})
	nativeMathSumPrecise = engine.RegisterNative(mathSumPrecise)
	nativeMathHypot      = engine.RegisterNative(mathHypot)
)

func initMath(cx *engine.ExecutionContext) {
	m := cx.NewLazyObject(cx.Intrinsic(value.IntrinsicObjectPrototype), initMathProperties)
	cx.FillBuiltinGlobal("Math", value.ObjectValue(m))
}

func initMathProperties(cx *engine.ExecutionContext, m *value.Object) {
	cx.Define(m, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Math"), value.FlagConfigurable)
	for _, c := range []struct {
		name  string
		value float64
	}{
		{name: "E", value: math.E},
		{name: "LN10", value: math.Ln10},
		{name: "LN2", value: math.Ln2},
		{name: "LOG10E", value: math.Log10E},
		{name: "LOG2E", value: math.Log2E},
		{name: "PI", value: math.Pi},
		{name: "SQRT1_2", value: math.Sqrt2 / 2},
		{name: "SQRT2", value: math.Sqrt2},
	} {
		constant(cx, m, wtf8.String(c.name), value.Number(c.value))
	}
	method(cx, m, "abs", 1, nativeMathAbs)
	method(cx, m, "acos", 1, nativeMathAcos)
	method(cx, m, "acosh", 1, nativeMathAcosh)
	method(cx, m, "asin", 1, nativeMathAsin)
	method(cx, m, "asinh", 1, nativeMathAsinh)
	method(cx, m, "atan", 1, nativeMathAtan)
	method(cx, m, "atanh", 1, nativeMathAtanh)
	method(cx, m, "cbrt", 1, nativeMathCbrt)
	method(cx, m, "ceil", 1, nativeMathCeil)
	method(cx, m, "cos", 1, nativeMathCos)
	method(cx, m, "cosh", 1, nativeMathCosh)
	method(cx, m, "exp", 1, nativeMathExp)
	method(cx, m, "expm1", 1, nativeMathExpm1)
	method(cx, m, "floor", 1, nativeMathFloor)
	method(cx, m, "fround", 1, nativeMathFround)
	method(cx, m, "f16round", 1, nativeMathF16round)
	method(cx, m, "log", 1, nativeMathLog)
	method(cx, m, "log1p", 1, nativeMathLog1p)
	method(cx, m, "log10", 1, nativeMathLog10)
	method(cx, m, "log2", 1, nativeMathLog2)
	method(cx, m, "round", 1, nativeMathRound)
	method(cx, m, "sign", 1, nativeMathSign)
	method(cx, m, "sin", 1, nativeMathSin)
	method(cx, m, "sinh", 1, nativeMathSinh)
	method(cx, m, "sqrt", 1, nativeMathSqrt)
	method(cx, m, "tan", 1, nativeMathTan)
	method(cx, m, "tanh", 1, nativeMathTanh)
	method(cx, m, "trunc", 1, nativeMathTrunc)
	method(cx, m, "clz32", 1, nativeMathClz32)
	method(cx, m, "atan2", 2, nativeMathAtan2)
	method(cx, m, "pow", 2, nativeMathPow)
	method(cx, m, "imul", 2, nativeMathImul)
	method(cx, m, "random", 0, nativeMathRandom)
	// Go's min and max of floats give NaN when an argument is NaN and order -0 below +0, as the
	// specification does.
	maxFn := method(cx, m, "max", 2, nativeMathMax)
	cx.SetExtremum(maxFn, engine.ExtremumMax)
	minFn := method(cx, m, "min", 2, nativeMathMin)
	cx.SetExtremum(minFn, engine.ExtremumMin)
	method(cx, m, "sumPrecise", 1, nativeMathSumPrecise)
	method(cx, m, "hypot", 2, nativeMathHypot)
}

var (
	nativeMathAbs      = registerMathUnary(math.Abs)
	nativeMathAcos     = registerMathUnary(acos)
	nativeMathAcosh    = registerMathUnary(math.Acosh)
	nativeMathAsin     = registerMathUnary(math.Asin)
	nativeMathAsinh    = registerMathUnary(math.Asinh)
	nativeMathAtan     = registerMathUnary(math.Atan)
	nativeMathAtanh    = registerMathUnary(math.Atanh)
	nativeMathCbrt     = registerMathUnary(math.Cbrt)
	nativeMathCeil     = registerMathUnary(math.Ceil)
	nativeMathCos      = registerMathUnary(math.Cos)
	nativeMathCosh     = registerMathUnary(cosh)
	nativeMathExp      = registerMathUnary(exp)
	nativeMathExpm1    = registerMathUnary(expm1)
	nativeMathFloor    = registerMathUnary(math.Floor)
	nativeMathFround   = registerMathUnary(mathFroundKernel)
	nativeMathF16round = registerMathUnary(numconv.RoundFloat16)
	nativeMathLog      = registerMathUnary(log)
	nativeMathLog1p    = registerMathUnary(math.Log1p)
	nativeMathLog10    = registerMathUnary(log10)
	nativeMathLog2     = registerMathUnary(log2)
	nativeMathRound    = registerMathUnary(mathRoundKernel)
	nativeMathSign     = registerMathUnary(mathSignKernel)
	nativeMathSin      = registerMathUnary(math.Sin)
	nativeMathSinh     = registerMathUnary(sinh)
	nativeMathSqrt     = registerMathUnary(math.Sqrt)
	nativeMathTan      = registerMathUnary(math.Tan)
	nativeMathTanh     = registerMathUnary(math.Tanh)
	nativeMathTrunc    = registerMathUnary(math.Trunc)
	nativeMathClz32    = registerMathUnary(mathClz32Kernel)
	nativeMathAtan2    = registerMathBinary(atan2)
	nativeMathPow      = registerMathBinary(numconv.NumberPow)
	nativeMathImul     = registerMathBinary(mathImulKernel)
)

// registerMathUnary registers the function of Math that f is the kernel of.
func registerMathUnary(f func(x float64) float64) value.Native {
	return engine.RegisterNativeWithKernels(mathUnaryNative(f), engine.Kernels{
		Number1:  f,
		Contract: shortContract,
	})
}

// mathUnaryNative returns the function of Math that f is the kernel of.
//
//go:noinline
func mathUnaryNative(f func(x float64) float64) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		if len(args) > 0 && args[0].IsNumber() {
			return value.Number(f(args[0].Number()))
		}
		return value.Number(f(cx.ToNumber(arg(args, 0))))
	}
}

// registerMathBinary registers the function of Math that f is the kernel of.
func registerMathBinary(f func(x, y float64) float64) value.Native {
	return engine.RegisterNativeWithKernels(mathBinaryNative(f), engine.Kernels{
		Number2:  f,
		Contract: shortContract,
	})
}

// mathBinaryNative returns the function of Math that f is the kernel of.
//
//go:noinline
func mathBinaryNative(f func(x, y float64) float64) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		x := cx.ToNumber(arg(args, 0))
		return value.Number(f(x, cx.ToNumber(arg(args, 1))))
	}
}

func mathFroundKernel(x float64) float64 {
	return float64(float32(x))
}

func mathRoundKernel(x float64) float64 {
	if x != x || math.IsInf(x, 0) || x == 0 {
		return x
	}
	if x < 0 && x >= -0.5 {
		return math.Copysign(0, -1)
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

func mathSignKernel(x float64) float64 {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return x
}

func mathClz32Kernel(x float64) float64 {
	return float64(bits.LeadingZeros32(numconv.ToUint32(x)))
}

func mathImulKernel(x, y float64) float64 {
	return float64(numconv.ToInt32(x) * numconv.ToInt32(y))
}

func mathRandom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(cx.RandomNumber())
}

func mathMax(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := math.Inf(-1)
	for i, a := range args {
		cx.PollAt(int64(i))
		var v float64
		if a.IsNumber() {
			v = a.Number()
		} else {
			v = cx.ToNumber(a)
		}
		r = max(r, v)
	}
	return value.Number(r)
}

func mathMaxKernel(x, y float64) float64 {
	return max(x, y)
}

func mathMin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := math.Inf(1)
	for i, a := range args {
		cx.PollAt(int64(i))
		var v float64
		if a.IsNumber() {
			v = a.Number()
		} else {
			v = cx.ToNumber(a)
		}
		r = min(r, v)
	}
	return value.Number(r)
}

func mathMinKernel(x, y float64) float64 {
	return min(x, y)
}

func mathSumPrecise(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(sumPrecise(cx, arg(args, 0)))
}

func mathHypot(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	var scale, sum, correction float64
	var inf, nan bool
	for i, a := range args {
		cx.PollAt(int64(i))
		var v float64
		if a.IsNumber() {
			v = a.Number()
		} else {
			v = cx.ToNumber(a)
		}
		n := math.Abs(v)
		switch {
		case math.IsInf(n, 0):
			inf = true
		case math.IsNaN(n):
			nan = true
		case n != 0:
			// The sum and its rounding correction are in units of scale².
			if n > scale {
				ratio := scale / n
				sum = sum * ratio * ratio
				correction = correction * ratio * ratio
				scale = n
			}
			scaled := n / scale
			term := scaled*scaled - correction
			next := sum + term
			correction = (next - sum) - term
			sum = next
		}
	}
	if inf {
		return value.Number(math.Inf(1))
	}
	if nan {
		return value.Number(math.NaN())
	}
	return value.Number(scale * math.Sqrt(sum))
}

// nativeStringIteratorNext is %StringIteratorPrototype%.next.
var nativeStringIteratorNext = engine.RegisterPlainIteratorNext(engine.IteratorClosureRealm, "next method called on an object that is not a string iterator", quiet.StringIteratorStep, nil)

var nativeGeneratorFunctionConstructor = engine.RegisterNative(generatorFunctionConstructor)

func initIterators(cx *engine.ExecutionContext) {
	objectProto := cx.Intrinsic(value.IntrinsicObjectPrototype)
	iterProto := cx.NewObject(objectProto)
	cx.SetIntrinsic(value.IntrinsicIteratorPrototype, iterProto)
	arrayIterProto := cx.NewObject(iterProto)
	cx.SetIntrinsic(value.IntrinsicArrayIteratorPrototype, arrayIterProto)
	stringIterProto := cx.NewObject(iterProto)
	cx.SetIntrinsic(value.IntrinsicStringIteratorPrototype, stringIterProto)
	gp := cx.NewObject(iterProto)
	cx.SetIntrinsic(value.IntrinsicGeneratorPrototype, gp)
	gf := cx.NewObject(cx.Intrinsic(value.IntrinsicFunctionPrototype))
	cx.SetIntrinsic(value.IntrinsicGeneratorFunctionPrototype, gf)

	symMethod(cx, iterProto, cx.WellKnownSymbol(value.SymbolIterator), "[Symbol.iterator]", 0, nativeReturnThis)

	arrayIterNext := cx.NewArrayIteratorNext()
	cx.Define(arrayIterProto, cx.InternUnpolled("next"), value.ObjectValue(arrayIterNext), value.FlagsHidden)
	cx.SetIntrinsic(value.IntrinsicArrayIteratorPrototypeNext, arrayIterNext)
	cx.Define(arrayIterProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Array Iterator"), value.FlagConfigurable)

	cx.SetIntrinsic(value.IntrinsicStringIteratorPrototypeNext, method(cx, stringIterProto, "next", 0, nativeStringIteratorNext))
	cx.Define(stringIterProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("String Iterator"), value.FlagConfigurable)

	cx.SetIntrinsic(value.IntrinsicGeneratorPrototypeNext, method(cx, gp, "next", 1, nativeGeneratorNext))
	method(cx, gp, "return", 1, nativeGeneratorReturn)
	method(cx, gp, "throw", 1, nativeGeneratorThrow)
	cx.Define(gp, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Generator"), value.FlagConfigurable)

	// The prototype chain of generator functions.
	cx.Define(gf, cx.Key(value.KeyPrototype), value.ObjectValue(gp), value.FlagConfigurable)
	cx.Define(gp, cx.Key(value.KeyConstructor), value.ObjectValue(gf), value.FlagConfigurable)
	functionKindConstructor(cx, "GeneratorFunction", nativeGeneratorFunctionConstructor, gf)
}

var (
	nativeGeneratorNext   = engine.RegisterNative(generatorNative("next", engine.ResumeNext))
	nativeGeneratorReturn = engine.RegisterNative(generatorNative("return", engine.ResumeReturn))
	nativeGeneratorThrow  = engine.RegisterNative(generatorNative("throw", engine.ResumeThrow))
)

// generatorNative returns the method name of generators, which resumes a generator in mode.
//
//go:noinline
func generatorNative(name string, mode engine.ResumeMode) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		r, ok := cx.ResumeGenerator(this, mode, arg(args, 0))
		if !ok {
			cx.ThrowTypeError(name + " method called on an object that is not a generator")
		}
		return r
	}
}

func generatorFunctionConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.CreateDynamicFunction(engine.GeneratorFunction, args)
}

// expOverflow is the largest argument for which e**x is finite.
const expOverflow = 7.09782712893383973096e+02

// exp returns e**x.
func exp(x float64) float64 {
	// Halving the argument keeps the subnormal results from being flushed to zero.
	if x < -708 {
		h := math.Exp(x / 2)
		return h * h
	}
	y := math.Exp(x)
	// math.Exp on amd64 overflows from 1023.5·ln 2 on (go.dev/issue/81995).
	// TODO: Remove this fallback once go.mod requires a Go release with the fix.
	if math.IsInf(y, 1) && x <= expOverflow {
		return expNearOverflow(x)
	}
	return y
}

// expNearOverflow returns e**x for 709 ≤ x ≤ expOverflow.
func expNearOverflow(x float64) float64 {
	// ln 2 = ln2Hi + ln2Lo, where 1024·ln2Hi has few enough bits to subtract from x exactly.
	const (
		ln2Hi = 6.93147180369123816490e-01
		ln2Lo = 1.90821492927058770002e-10
	)
	// e**x = 2**1024 · e**(hi-lo), and hi-lo rounds to r with the error (hi-r)-lo.
	hi := x - 1024*ln2Hi
	lo := 1024 * ln2Lo
	r := hi - lo
	m := math.Expm1(r)
	y := 1 + (m + (1+m)*((hi-r)-lo))
	return y * 0x1p1023 * 2
}

// expm1 returns e**x - 1.
func expm1(x float64) float64 {
	if x >= expOverflow {
		return exp(x)
	}
	return math.Expm1(x)
}

// cosh returns the hyperbolic cosine of x.
func cosh(x float64) float64 {
	// math.Cosh overflows wherever math.Exp does.
	if a := math.Abs(x); a > 709 {
		return halfExp(a)
	}
	return math.Cosh(x)
}

// sinh returns the hyperbolic sine of x.
func sinh(x float64) float64 {
	// math.Sinh overflows wherever math.Exp does.
	if a := math.Abs(x); a > 709 {
		return math.Copysign(halfExp(a), x)
	}
	return math.Sinh(x)
}

// halfExp returns e**a / 2 for a > 709, which is cosh(a) and sinh(a) to double precision.
func halfExp(a float64) float64 {
	if a > expOverflow {
		h := math.Exp(a / 2)
		return h * (h / 2)
	}
	return exp(a) / 2
}

// atan2 returns the arc tangent of y/x, using the signs of both to pick the quadrant.
func atan2(y, x float64) float64 {
	r := math.Atan2(y, x)
	// With y < 0 and x < 0, a quotient that underflows to +0 must still give the third
	// quadrant.
	if r == math.Pi && y < 0 {
		return -math.Pi
	}
	return r
}

func acos(x float64) float64 {
	// The half-angle identity avoids cancellation near 1.
	switch {
	case x > 0.5:
		return 2 * math.Asin(math.Sqrt((1-x)/2))
	case x < -0.5:
		return math.Pi - 2*math.Asin(math.Sqrt((1+x)/2))
	}
	return math.Acos(x)
}

func log(x float64) float64 {
	// Normalize subnormals before calling math.Log (golang/go#56600).
	if x > 0 && x < 0x1p-1022 {
		return math.Log(x*0x1p54) - 54*math.Ln2
	}
	return math.Log(x)
}

// log10 returns the decimal logarithm of x, exactly n for the normal double nearest to 10**n.
func log10(x float64) float64 {
	if x > 0 && x < 0x1p-1022 {
		return math.Log10(x*0x1p54) - 54*math.Log10(2)
	}
	r := math.Log10(x)
	// A subnormal nearest to 10**n is too far from it for n to be its logarithm.
	if n := math.Round(r); n != r && n >= -307 && math.Abs(r-n) < 1e-12 && x == numconv.Pow10(int(n)) {
		return n
	}
	return r
}

// log2 returns the binary logarithm of x.
func log2(x float64) float64 {
	// math.Log2 adds the exponent to the logarithm of the fraction, which cancels just above 1.
	if x > 1 && x < 2 {
		return math.Log(x) * (1 / math.Ln2)
	}
	return math.Log2(x)
}

// sumPreciseBits is the precision that holds the exact sum of up to 2^53 finite numbers.
const sumPreciseBits = 1074 + 1024 + 53 + 1

// sumPrecise implements Math.sumPrecise.
func sumPrecise(cx *engine.ExecutionContext, items value.Value) float64 {
	cx.RequireObjectCoercible(items, "Math.sumPrecise")
	it, next := cx.GetIterator(items)
	const (
		minusZero = iota
		finite
		plusInf
		minusInf
		notANumber
	)
	state := minusZero
	sum := new(big.Float).SetPrec(sumPreciseBits)
	var x big.Float
	count := 0.0
	cx.IterateRecord(it, next, func(v value.Value) bool {
		count++
		if count >= 1<<53 {
			cx.ThrowRangeError("Math.sumPrecise: too many values")
		}
		if !v.IsNumber() {
			cx.ThrowTypeError("Math.sumPrecise: " + cx.DisplayString(v) + " is not a number")
		}
		n := v.Number()
		switch {
		case state == notANumber:
		case n != n:
			state = notANumber
		case math.IsInf(n, 1):
			if state == minusInf {
				state = notANumber
			} else {
				state = plusInf
			}
		case math.IsInf(n, -1):
			if state == plusInf {
				state = notANumber
			} else {
				state = minusInf
			}
		case n == 0 && math.Signbit(n):
		case state == minusZero || state == finite:
			state = finite
			sum.Add(sum, x.SetFloat64(n))
		}
		return true
	})
	switch state {
	case notANumber:
		return math.NaN()
	case plusInf:
		return math.Inf(1)
	case minusInf:
		return math.Inf(-1)
	case minusZero:
		return math.Copysign(0, -1)
	}
	f, _ := sum.Float64()
	return f
}
