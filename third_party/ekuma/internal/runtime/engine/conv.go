// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"errors"
	"math"
	"math/big"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// hint is the preferred type of ToPrimitive.
type hint uint8

const (
	HintDefault hint = iota
	HintNumber
	HintString
)

// ToPrimitive implements ToPrimitive.
func (cx *ExecutionContext) ToPrimitive(v heap.Value, h hint) heap.Value {
	if !v.IsObject() {
		return v
	}
	if m := cx.GetMethod(v, cx.WellKnownSymbol(heap.SymbolToPrimitive)); m != nil {
		var name wtf8.String = "default"
		switch h {
		case HintNumber:
			name = "number"
		case HintString:
			name = "string"
		}
		r := cx.Call(m, v, cx.NewString(name))
		if r.IsObject() {
			cx.ThrowTypeError("cannot convert object to primitive value")
		}
		return r
	}
	return cx.OrdinaryToPrimitive(heap.ValueRawObject(v), h)
}

// OrdinaryToPrimitive implements OrdinaryToPrimitive. h is [HintString] or [HintNumber].
func (cx *ExecutionContext) OrdinaryToPrimitive(o *heap.Object, h hint) heap.Value {
	first, second := cx.Key(heap.KeyValueOf), cx.Key(heap.KeyToString)
	if h == HintString {
		first, second = second, first
	}
	v := heap.RawObjectValue(o)
	for _, name := range [2]*heap.Object{first, second} {
		if m := cx.GetV(v, name); m.IsCallable() {
			if r := cx.Call(heap.ValueRawObject(m), v); !r.IsObject() {
				return r
			}
		}
	}
	cx.ThrowTypeError("cannot convert object to primitive value")
	return heap.Undefined
}

// GetMethod implements GetMethod: the callable property key of v, or nil when it is undefined or null.
func (cx *ExecutionContext) GetMethod(v heap.Value, key *heap.Object) *heap.Object {
	m := cx.GetV(v, key)
	if m.IsNullish() {
		return nil
	}
	if !m.IsCallable() {
		cx.ThrowTypeError(wtf8.DisplayUTF8(cx.KeyString(heap.NamedKey(key))) + " is not a function")
	}
	return heap.ValueRawObject(m)
}

// ToNumber implements ToNumber.
func (cx *ExecutionContext) ToNumber(v heap.Value) float64 {
	o := heap.ValueRawObject(v)
	if o == nil {
		return math.NaN()
	}
	if v.IsNumber() {
		return v.Number()
	}
	switch heap.ObjectKind(o) {
	case heap.KindNull, heap.KindFalse:
		return 0
	case heap.KindTrue:
		return 1
	case heap.KindString:
		if n := len(heap.ObjectRawString(o)); n > 0 && n <= shortstrings.MaxBytes {
			if f, ok := shortstrings.ParseShortFloat(heap.ValueShortStringBits(v), n); ok {
				return f
			}
		}
		return numconv.StringToNumber(cx, v.String())
	case heap.KindSymbol:
		cx.ThrowTypeError("cannot convert a Symbol value to a number")
	case heap.KindBigInt:
		cx.ThrowTypeError("cannot convert a BigInt value to a number")
	}
	if !v.IsObject() {
		panic("engine: internal value passed to ToNumber")
	}
	return cx.ToNumber(cx.ToPrimitive(v, HintNumber))
}

// ToNumeric implements ToNumeric: the result is a number or a BigInt.
func (cx *ExecutionContext) ToNumeric(v heap.Value) heap.Value {
	if v.IsNumber() {
		return v
	}
	if v.IsObject() {
		v = cx.ToPrimitive(v, HintNumber)
	}
	if !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindBigInt {
		return v
	}
	return heap.Number(cx.ToNumber(v))
}

// ToIntegerOrInfinity implements ToIntegerOrInfinity.
func (cx *ExecutionContext) ToIntegerOrInfinity(v heap.Value) float64 {
	if v.IsNumber() {
		return numconv.ToIntegerOrInfinity(v.Number())
	}
	return numconv.ToIntegerOrInfinity(cx.ToNumber(v))
}

// ToInt32 implements ToInt32.
func (cx *ExecutionContext) ToInt32(v heap.Value) int32 {
	if v.IsNumber() {
		return numconv.ToInt32(v.Number())
	}
	return numconv.ToInt32(cx.ToNumber(v))
}

// ToUint32 implements ToUint32.
func (cx *ExecutionContext) ToUint32(v heap.Value) uint32 {
	if v.IsNumber() {
		return numconv.ToUint32(v.Number())
	}
	return numconv.ToUint32(cx.ToNumber(v))
}

// ToString implements ToString.
func (cx *ExecutionContext) ToString(v heap.Value) wtf8.String {
	o := heap.ValueRawObject(v)
	if o == nil {
		return "undefined"
	}
	if v.IsNumber() {
		return numconv.NumberToString(v.Number())
	}
	switch heap.ObjectKind(o) {
	case heap.KindString:
		return v.String()
	case heap.KindNull:
		return "null"
	case heap.KindFalse:
		return "false"
	case heap.KindTrue:
		return "true"
	case heap.KindSymbol:
		cx.ThrowTypeError("cannot convert a Symbol value to a string")
	case heap.KindBigInt:
		return cx.BigIntToString(v, 10)
	}
	if !v.IsObject() {
		panic("engine: internal value passed to ToString")
	}
	return cx.ToString(cx.ToPrimitive(v, HintString))
}

// ToStringValue implements ToString and returns the result as a value.
func (cx *ExecutionContext) ToStringValue(v heap.Value) heap.Value {
	if !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindString {
		return v
	}
	return cx.toStringValue(v)
}

func (cx *ExecutionContext) toStringValue(v heap.Value) heap.Value {
	if v.IsObject() {
		return cx.ToStringValue(cx.ToPrimitive(v, HintString))
	}
	if v.IsNumber() {
		return cx.Quiet().NumberToString(v.Number())
	}
	return cx.NewString(cx.ToString(v))
}

// ToObject implements ToObject.
func (cx *ExecutionContext) ToObject(v heap.Value) *heap.Object {
	if v.IsObject() {
		return heap.ValueRawObject(v)
	}
	o := heap.ValueRawObject(v)
	if o == nil {
		cx.ThrowTypeError("cannot convert undefined or null to object")
	}
	if v.IsNumber() {
		return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, cx.Intrinsic(heap.IntrinsicNumberPrototype)), heap.ClassNumber, v.Number())
	}
	switch heap.ObjectKind(o) {
	case heap.KindNull:
		cx.ThrowTypeError("cannot convert undefined or null to object")
	case heap.KindFalse, heap.KindTrue:
		return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, cx.Intrinsic(heap.IntrinsicBooleanPrototype)), heap.ClassBoolean, heap.ObjectKind(o) == heap.KindTrue)
	case heap.KindString:
		return cx.NewStringObject(v, cx.Intrinsic(heap.IntrinsicStringPrototype))
	case heap.KindSymbol:
		return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, cx.Intrinsic(heap.IntrinsicSymbolPrototype)), heap.ClassSymbol, o)
	case heap.KindBigInt:
		return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, cx.Intrinsic(heap.IntrinsicBigIntPrototype)), heap.ClassBigInt, v)
	}
	panic("engine: internal value reached ToObject")
}

// NewStringObject returns the String object that wraps the string s.
func (cx *ExecutionContext) NewStringObject(s heap.Value, proto *heap.Object) *heap.Object {
	so := heap.ValueMaterializeString(s)
	w := heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassString, so)
	heap.SpaceAdd(cx.space, w, cx.Key(heap.KeyLength), heap.Number(float64(heap.ObjectStringLength(so))), 0)
	return w
}

// RequireObjectCoercible throws a TypeError when v is undefined or null.
func (cx *ExecutionContext) RequireObjectCoercible(v heap.Value, what string) {
	if v.IsNullish() {
		cx.ThrowTypeError(what + " called on null or undefined")
	}
}

func (cx *ExecutionContext) bigIntParseLimit() int {
	return int(min(maxBigIntBits, heap.SpaceMaxBigIntResultBits(cx.space)))
}

// ToBigInt implements ToBigInt. The result is a BigInt.
func (cx *ExecutionContext) ToBigInt(v heap.Value) heap.Value {
	p := cx.ToPrimitive(v, HintNumber)
	if p.IsNumber() {
		cx.ThrowTypeError("cannot convert " + string(numconv.NumberToString(p.Number())) + " to a BigInt")
	}
	if p.IsUndefined() {
		cx.ThrowTypeError("cannot convert undefined to a BigInt")
	}
	switch heap.ObjectKind(heap.ValueRawObject(p)) {
	case heap.KindBigInt:
		return p
	case heap.KindNull:
		cx.ThrowTypeError("cannot convert null to a BigInt")
	case heap.KindFalse:
		return cx.NewBigIntInt64(0)
	case heap.KindTrue:
		return cx.NewBigIntInt64(1)
	case heap.KindString:
		s := p.String()
		if n, ok := numconv.ParseSmallBigInt(s); ok {
			return cx.NewBigIntInt64(n)
		}
		i, err := numconv.StringToBigInt(cx, s, cx.bigIntParseLimit())
		switch {
		case errors.Is(err, numconv.ErrNotBigInt):
			cx.ThrowSyntaxError("cannot convert " + cx.DisplayString(p) + " to a BigInt")
		case errors.Is(err, numconv.ErrBigIntTooLarge):
			cx.ThrowRangeError("maximum BigInt size exceeded")
		}
		return cx.NewBigInt(i)
	case heap.KindSymbol:
		cx.ThrowTypeError("cannot convert a Symbol value to a BigInt")
	}
	panic("engine: internal value reached ToBigInt")
}

// looseEquals implements IsLooselyEqual.
func (cx *ExecutionContext) looseEquals(a, b heap.Value) bool {
	for {
		if a.IsNumber() && b.IsNumber() {
			return a.Number() == b.Number()
		}
		if !a.IsUndefined() && !b.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(a)) == heap.ObjectKind(heap.ValueRawObject(b)) {
			return heap.IsStrictlyEqual(cx, a, b)
		}
		an, bn := a.IsNullish(), b.IsNullish()
		if an || bn {
			// B.3.6.2: an object with [[IsHTMLDDA]] equals undefined and null.
			return an && bn || heap.ValueIsHTMLDDA(a) || heap.ValueIsHTMLDDA(b)
		}
		ak, bk := kindOf(a), kindOf(b)
		switch {
		case a.IsObject() && b.IsObject():
			return heap.ValueRawObject(a) == heap.ValueRawObject(b)
		case a.IsObject():
			a = cx.ToPrimitive(a, HintDefault)
		case b.IsObject():
			b = cx.ToPrimitive(b, HintDefault)
		case a.IsBool():
			a = heap.Number(cx.ToNumber(a))
		case b.IsBool():
			b = heap.Number(cx.ToNumber(b))
		case ak == heap.KindSymbol || bk == heap.KindSymbol:
			return false
		case ak == heap.KindBigInt || bk == heap.KindBigInt:
			return cx.compareBigIntMixed(a, b) == heap.CmpEqual
		default:
			// A number and a string.
			return cx.ToNumber(a) == cx.ToNumber(b)
		}
	}
}

// kindOf returns the kind of v.
func kindOf(v heap.Value) heap.Kind {
	if v.IsUndefined() {
		return heap.KindUndefined
	}
	return heap.ObjectKind(heap.ValueRawObject(v))
}

// compareBigIntMixed compares a BigInt with a BigInt, a number or a string, in either order.
func (cx *ExecutionContext) compareBigIntMixed(a, b heap.Value) heap.CmpResult {
	if x, ok := a.BigInt64(); ok {
		if y, ok := b.BigInt64(); ok {
			return heap.CompareInt64s(x, y)
		}
		if b.IsNumber() {
			return heap.CompareInt64Number(x, b.Number())
		}
	} else if y, ok := b.BigInt64(); ok && a.IsNumber() {
		return heap.CompareInt64Number(y, a.Number()).Reverse()
	}
	if !a.IsBigInt() {
		return cx.compareBigIntLeft(b.BigInt(), a).Reverse()
	}
	return cx.compareBigIntLeft(a.BigInt(), b)
}

func (cx *ExecutionContext) compareBigIntLeft(x *big.Int, b heap.Value) heap.CmpResult {
	switch {
	case b.IsBigInt():
		return heap.CmpResult(heap.CompareBigInts(cx, x, b.BigInt()) + 1)
	case b.IsNumber():
		return compareBigFloat(x, b.Number())
	case b.IsString():
		limit := cx.bigIntParseLimit()
		cmp, ok := numconv.CompareBigIntString(cx, x, b.String(), limit)
		if ok {
			return heap.CmpResult(cmp + 1)
		}
	}
	return heap.CmpUndefined
}

func compareBigFloat(x *big.Int, f float64) heap.CmpResult {
	switch {
	case f != f:
		return heap.CmpUndefined
	case math.IsInf(f, 1):
		return heap.CmpLess
	case math.IsInf(f, -1):
		return heap.CmpGreater
	}
	xs := x.Sign()
	if xs == 0 {
		switch {
		case f == 0:
			return heap.CmpEqual
		case f > 0:
			return heap.CmpLess
		default:
			return heap.CmpGreater
		}
	}
	if xs < 0 {
		if f >= 0 || f > -1 {
			return heap.CmpLess
		}
	} else {
		if f <= 0 || f < 1 {
			return heap.CmpGreater
		}
	}
	bl := x.BitLen()
	if bl > 1024 {
		if xs > 0 {
			return heap.CmpGreater
		}
		return heap.CmpLess
	}
	// |f| >= 1 and finite, so 2^exp <= |f| < 2^(exp+1), while 2^(bl-1) <= |x| < 2^bl.
	exp := int((math.Float64bits(f)>>52)&0x7ff) - 1023
	if bl != exp+1 {
		if (bl > exp+1) == (xs > 0) {
			return heap.CmpGreater
		}
		return heap.CmpLess
	}
	return heap.CmpResult(new(big.Float).SetInt(x).Cmp(big.NewFloat(f)) + 1)
}

// compare implements IsLessThan for a and b, converting a first when leftFirst is set.
func (cx *ExecutionContext) compare(a, b heap.Value, leftFirst bool) heap.CmpResult {
	if a.IsNumber() && b.IsNumber() {
		return heap.CompareNumbers(a.Number(), b.Number())
	}
	if leftFirst {
		a = cx.ToPrimitive(a, HintNumber)
		b = cx.ToPrimitive(b, HintNumber)
	} else {
		b = cx.ToPrimitive(b, HintNumber)
		a = cx.ToPrimitive(a, HintNumber)
	}
	if a.IsString() && b.IsString() {
		return heap.CmpResult(heap.CompareStrings(cx, a, b) + 1)
	}
	if kindOf(a) == heap.KindBigInt || kindOf(b) == heap.KindBigInt {
		if !a.IsNumber() && !a.IsBigInt() && !a.IsString() {
			a = heap.Number(cx.ToNumber(a))
		}
		if !b.IsNumber() && !b.IsBigInt() && !b.IsString() {
			b = heap.Number(cx.ToNumber(b))
		}
		return cx.compareBigIntMixed(a, b)
	}
	return heap.CompareNumbers(cx.ToNumber(a), cx.ToNumber(b))
}

// addValues implements the + operator for operands that are not both numbers.
func (cx *ExecutionContext) addValues(a, b heap.Value) heap.Value {
	if x, ok := a.BigInt64(); ok && heap.SpaceMaxBigIntResultBits(cx.space) >= heap.MaxBigInt64Bits {
		if y, ok := b.BigInt64(); ok {
			if s, ok := heap.Add64(x, y); ok {
				return heap.BigIntFromInt64(s)
			}
		}
	}
	if a.IsObject() {
		a = cx.ToPrimitive(a, HintDefault)
	}
	if b.IsObject() {
		b = cx.ToPrimitive(b, HintDefault)
	}
	as, bs := a.IsString(), b.IsString()
	if as && bs {
		return cx.Concat(a, b)
	}
	if as || bs {
		// The sum of a number and the empty string, in either order, is the string of the number.
		// RawString() of every kind of string has the byte length of its contents.
		if as && b.IsNumber() {
			if len(heap.ObjectRawString(heap.ValueRawObject(a))) == 0 {
				return cx.toStringValue(b)
			}
			var buf [32]byte
			return cx.concatStringASCIIBytes(a, numconv.AppendNumber(buf[:0], b.Number()))
		}
		if bs && a.IsNumber() {
			if len(heap.ObjectRawString(heap.ValueRawObject(b))) == 0 {
				return cx.toStringValue(a)
			}
			var buf [32]byte
			return cx.concatASCIIBytesString(numconv.AppendNumber(buf[:0], a.Number()), b)
		}
		var x, y wtf8.String
		if as {
			x = heap.ValueRawString(a)
		} else {
			x = cx.ToString(a)
		}
		if bs {
			y = heap.ValueRawString(b)
		} else {
			y = cx.ToString(b)
		}
		return cx.concat(a, x, b, y)
	}
	a, b = cx.ToNumeric(a), cx.ToNumeric(b)
	if a.IsNumber() && b.IsNumber() {
		return heap.Number(a.Number() + b.Number())
	}
	if a.IsNumber() || b.IsNumber() {
		cx.ThrowTypeError("cannot mix BigInt and other types, use explicit conversions")
	}
	return cx.addBigInts(a, b)
}

// LengthOfArrayLike implements LengthOfArrayLike.
func (cx *ExecutionContext) LengthOfArrayLike(o *heap.Object) int64 {
	if heap.ObjectKind(o) == heap.KindArray {
		return int64(heap.ObjectLength(o))
	}
	return numconv.ToLength(cx.ToNumber(cx.GetV(heap.RawObjectValue(o), cx.Key(heap.KeyLength))))
}

// InitialArrayLikeCap returns a bounded initial slice capacity for collecting elements from an
// untrusted array-like object of length n, so a huge reported length cannot trigger a large
// upfront allocation before element reads run.
func InitialArrayLikeCap(n int64) int {
	return int(min(max(n, 0), 1024))
}
