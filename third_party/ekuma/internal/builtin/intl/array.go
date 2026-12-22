// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// joinLocaleStrings implements the toLocaleString methods of arrays for the first n elements of
// the object o.
func joinLocaleStrings(cx *engine.ExecutionContext, o *value.Object, n int64, args []value.Value) value.Value {
	if !cx.EnterLocaleJoin(o) {
		return cx.NewString("")
	}
	defer cx.LeaveLocaleJoin()
	locales, options := arg(args, 0), arg(args, 1)
	method := cx.Key(value.KeyToLocaleString)
	overflow := n-1 > int64(limits.MaxStringLength)
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	var length int64
	for i := int64(0); i < n; {
		if i > 0 {
			cx.Poll()
		}
		i = joinLocaleRun(cx, &b, &length, o, i, min(n, i+poll.Interval), n, method, locales, options, overflow)
	}
	if overflow {
		cx.ThrowRangeError("invalid string length")
	}
	return cx.NewBuilderString(&b.Builder)
}

// joinLocaleRun writes the locale strings of elements of o from i up to end, or further when
// holes follow, to b, and returns the index after the last one it wrote. When overflow is true,
// lengths are counted in length without writing to b, throwing RangeError when length exceeds MaxStringLength.
func joinLocaleRun(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, length *int64, o *value.Object, i, end, n int64, method *value.Object, locales, options value.Value, overflow bool) int64 {
	for ; i < end; i++ {
		if i > 0 {
			if overflow {
				if *length >= int64(limits.MaxStringLength) {
					cx.ThrowRangeError("invalid string length")
				}
				*length++
			} else if !b.TryWriteString(cx, ",") {
				cx.ThrowRangeError("invalid string length")
			}
		}
		e, ok := value.Element(o, i)
		if !ok {
			if j := cx.Quiet().SkipHoles(o, i, n); j > i {
				// The indices from i to j-1 read as undefined.
				if count := j - 1 - i; count > 0 {
					if overflow {
						if count > int64(limits.MaxStringLength)-*length {
							cx.ThrowRangeError("invalid string length")
						}
						*length += count
					} else if count > int64(b.Limit) || !b.TryWriteRepeated(cx, ",", int(count)) {
						cx.ThrowRangeError("invalid string length")
					}
				}
				i = j - 1
				e = value.Undefined
			} else {
				cx.Poll()
				var key value.PropKey
				if i <= value.MaxArrayIndex {
					key = value.IndexKey(uint32(i))
				} else {
					key = cx.ToPropertyKey(value.Number(float64(i)))
				}
				e = cx.Get(o, key)
			}
		}
		if !e.IsNullish() {
			s := cx.ToString(cx.CallValue(cx.GetV(e, method), e, locales, options))
			if overflow {
				if int64(len(s)) > int64(limits.MaxStringLength)-*length {
					cx.ThrowRangeError("invalid string length")
				}
				*length += int64(len(s))
			} else if !b.TryWriteString(cx, s) {
				cx.ThrowRangeError("invalid string length")
			}
		}
	}
	return i
}

var nativeArrayToLocaleString = engine.RegisterNative(arrayToLocaleString)

// ArrayToLocaleString implements ECMA-402 Array.prototype.toLocaleString.
var ArrayToLocaleString = nativeArrayToLocaleString

func arrayToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	return joinLocaleStrings(cx, o, cx.LengthOfArrayLike(o), args)
}

var nativeTypedArrayToLocaleString = engine.RegisterNative(typedArrayToLocaleString)

// TypedArrayToLocaleString implements the ECMA-402 typed array locale method.
var TypedArrayToLocaleString = nativeTypedArrayToLocaleString

func typedArrayToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	// ValidateTypedArray.
	t := value.TypedArrayData(this)
	if t == nil {
		cx.ThrowTypeError("%TypedArray%.prototype.toLocaleString: this is not a typed array")
	}
	n, ok := t.Length()
	if !ok {
		cx.ThrowTypeError("%TypedArray%.prototype.toLocaleString: the typed array is detached or out of bounds")
	}
	return joinLocaleStrings(cx, this.Object(), int64(n), args)
}
