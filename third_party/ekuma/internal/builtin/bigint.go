// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// low64 returns i modulo 2^64.
func low64(i *big.Int) uint64 {
	var u uint64
	for k, w := range i.Bits() {
		if k*bits.UintSize >= 64 {
			break
		}
		u |= uint64(w) << (k * bits.UintSize)
	}
	if i.Sign() < 0 {
		// The low bits of the two's complement.
		u = -u
	}
	return u
}

func thisBigInt(cx *engine.ExecutionContext, this value.Value, what string) value.Value {
	if this.IsBigInt() {
		return this
	}
	return thisBigIntObject(cx, this, what)
}

// thisBigIntObject is thisBigInt for a receiver that is not a BigInt.
func thisBigIntObject(cx *engine.ExecutionContext, this value.Value, what string) value.Value {
	v, ok := value.ThisBigIntValue(this)
	if !ok {
		cx.ThrowTypeError("BigInt.prototype." + what + " requires that 'this' be a BigInt")
	}
	return v
}

var (
	// The kernel converts an integer that fits in an int64, which cannot throw.
	nativeBigIntConstructor = engine.RegisterNativeWithKernels(bigIntConstructor, engine.Kernels{
		Method1:  quiet.BigIntConstructorKernel,
		Contract: shortContract,
	})
	nativeBigIntAsIntN         = engine.RegisterNative(bigIntAsIntN)
	nativeBigIntAsUintN        = engine.RegisterNative(bigIntAsUintN)
	nativeBigIntToString       = engine.RegisterNative(bigIntToString)
	nativeBigIntToLocaleString = engine.RegisterNative(bigIntToLocaleString)
	nativeBigIntValueOf        = engine.RegisterNative(bigIntValueOf)
)

// initBigInt defines BigInt.
func initBigInt(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicBigIntPrototype, proto)
	ctor := lazyConstructor(cx, "BigInt", 1, value.IntrinsicBigIntPrototype, nativeBigIntConstructor)
	method(cx, ctor, "asIntN", 2, nativeBigIntAsIntN)
	method(cx, ctor, "asUintN", 2, nativeBigIntAsUintN)

	method(cx, proto, "toString", 0, nativeBigIntToString)
	toLocaleString := nativeBigIntToLocaleString
	if h := intlHooksOf(cx); h.BigIntToLocaleString != (value.Native{}) {
		toLocaleString = h.BigIntToLocaleString
	}
	method(cx, proto, "toLocaleString", 0, toLocaleString)
	method(cx, proto, "valueOf", 0, nativeBigIntValueOf)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("BigInt"), value.FlagConfigurable)
}

func bigIntConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if cx.GetNewTarget() != nil {
		cx.ThrowTypeError("BigInt is not a constructor")
	}
	p := cx.ToPrimitive(arg(args, 0), engine.HintNumber)
	if p.IsNumber() {
		return numberToBigInt(cx, p.Number())
	}
	return cx.ToBigInt(p)
}

func bigIntAsIntN(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	width := toIndex(cx, arg(args, 0))
	x := cx.ToBigInt(arg(args, 1))
	if width == 0 {
		return cx.NewBigIntInt64(0)
	}
	if n, ok := x.BigInt64(); ok {
		if width >= 64 {
			return x
		}
		// Keep the low bits and extend the sign bit among them.
		s := 64 - width
		return cx.NewBigIntInt64(n << s >> s)
	}
	i := x.BigInt()
	// i already lies in [-2^(width-1), 2^(width-1)).
	if int64(i.BitLen()) < width {
		return x
	}
	if i.Sign() < 0 && int64(i.BitLen()) == width && int64(i.TrailingZeroBits()) == width-1 {
		return x
	}
	if width <= 64 {
		s := 64 - width
		return cx.NewBigIntInt64(int64(low64(i)) << s >> s)
	}
	cx.CheckBigIntBits(width)
	return cx.NewBigInt(truncateBigIntBits(cx, i, width, true))
}

func bigIntAsUintN(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	width := toIndex(cx, arg(args, 0))
	x := cx.ToBigInt(arg(args, 1))
	if n, ok := x.BigInt64(); ok && width <= 64 {
		u := uint64(n)
		if width < 64 {
			u &= 1<<width - 1
		}
		return cx.NewBigIntUint64(u)
	}
	i := x.BigInt()
	if i.Sign() >= 0 && int64(i.BitLen()) <= width {
		return x
	}
	if width <= 64 {
		u := low64(i)
		if width < 64 {
			u &= 1<<width - 1
		}
		return cx.NewBigIntUint64(u)
	}
	cx.CheckBigIntBits(width)
	return cx.NewBigInt(truncateBigIntBits(cx, i, width, false))
}

// truncateBigIntBits returns the low width bits of i in two's complement, interpreted as signed
// or unsigned, polling periodically over large word slices.
func truncateBigIntBits(cx *engine.ExecutionContext, i *big.Int, width int64, signed bool) *big.Int {
	nWords := int((width + bits.UintSize - 1) / bits.UintSize)
	rem := uint(width % bits.UintSize)
	topMask := ^big.Word(0)
	if rem != 0 {
		topMask = (big.Word(1) << rem) - 1
	}
	src := i.Bits()
	var out []big.Word
	if i.Sign() >= 0 {
		low := min(len(src), nWords)
		if low >= poll.Interval/8 {
			cx.Poll()
		}
		out = make([]big.Word, low)
		for k := range low {
			cx.PollAt(int64(k))
			out[k] = src[k]
		}
		if low == nWords && nWords > 0 {
			out[nWords-1] &= topMask
		}
	} else {
		if nWords >= poll.Interval/8 {
			cx.Poll()
		}
		out = make([]big.Word, nWords)
		carry := uint(1)
		for k := range nWords {
			cx.PollAt(int64(k))
			var w big.Word
			if k < len(src) {
				w = src[k]
			}
			sum, c := bits.Add(uint(^w), carry, 0)
			out[k] = big.Word(sum)
			carry = c
		}
		if nWords > 0 {
			out[nWords-1] &= topMask
		}
	}
	if !signed {
		return new(big.Int).SetBits(out)
	}
	signWord := int((width - 1) / bits.UintSize)
	signBit := big.Word(1) << uint((width-1)%bits.UintSize)
	if len(out) <= signWord || out[signWord]&signBit == 0 {
		return new(big.Int).SetBits(out)
	}
	// Negative result: -(2^width - out). Passing len(out) <= signWord guarantees len(out) == nWords.
	carry := uint(1)
	for k := range nWords {
		cx.PollAt(int64(k))
		sum, c := bits.Add(uint(^out[k]), carry, 0)
		out[k] = big.Word(sum)
		carry = c
	}
	out[nWords-1] &= topMask
	r := new(big.Int).SetBits(out)
	return r.Neg(r)
}

func bigIntToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	x := thisBigInt(cx, this, "toString")
	radix := 10.0
	if r := arg(args, 0); !r.IsUndefined() {
		radix = cx.ToIntegerOrInfinity(r)
	}
	if radix < 2 || radix > 36 {
		cx.ThrowRangeError("toString() radix must be between 2 and 36")
	}
	return cx.NewString(cx.BigIntToString(x, int(radix)))
}

func bigIntToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	x := thisBigInt(cx, this, "toLocaleString")
	return cx.NewString(cx.ToString(x))
}

func bigIntValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return thisBigInt(cx, this, "valueOf")
}

// numberToBigInt implements NumberToBigInt.
func numberToBigInt(cx *engine.ExecutionContext, n float64) value.Value {
	if n != math.Trunc(n) || math.IsInf(n, 0) {
		cx.ThrowRangeError("the number " + string(numconv.NumberToString(n)) + " cannot be converted to a BigInt because it is not an integer")
	}
	if i, ok := numconv.ExactInt64(n); ok {
		return cx.NewBigIntInt64(i)
	}
	i, _ := big.NewFloat(n).Int(nil)
	return cx.NewBigInt(i)
}

// toIndex implements ToIndex.
func toIndex(cx *engine.ExecutionContext, v value.Value) int64 {
	i := cx.ToIntegerOrInfinity(v)
	if i < 0 || i > numconv.MaxSafeInteger {
		cx.ThrowRangeError("invalid index " + cx.DisplayString(v))
	}
	return int64(i)
}
