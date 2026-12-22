// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func StringConstructorKernel(q Context, this, x heap.Value) (heap.Value, bool) {
	if x.IsString() {
		return x, true
	}
	if x.IsNumber() {
		return q.NumberToString(x.Number()), true
	}
	return heap.Undefined, false
}

func StringFromCharCodeKernel(q Context, this, x heap.Value) (heap.Value, bool) {
	if !x.IsNumber() {
		return heap.Undefined, false
	}
	return q.unitString(uint16(numconv.ToUint32(x.Number()))), true
}

func StringCharAtKernel(q Context, this, x heap.Value) (heap.Value, bool) {
	if !this.IsString() || !x.IsNumber() {
		return heap.Undefined, false
	}
	return UnitStringAt(q, this, numconv.ToIntegerOrInfinity(x.Number())), true
}

func StringCharCodeAtKernel(q Context, this, x heap.Value) (heap.Value, bool) {
	if !this.IsString() || !x.IsNumber() {
		return heap.Undefined, false
	}
	return CodeUnitAt(q, this, numconv.ToIntegerOrInfinity(x.Number())), true
}

func StringIndexOfKernel(q Context, this, sub heap.Value) (heap.Value, bool) {
	if !this.IsString() || !sub.IsString() {
		return heap.Undefined, false
	}
	return heap.Number(float64(this.UnitIndexOf(q.realm, sub, 0))), true
}

func StringIncludesKernel(q Context, this, sub heap.Value) (heap.Value, bool) {
	if !this.IsString() || !sub.IsString() {
		return heap.Undefined, false
	}
	return heap.Bool(this.UnitIndexOf(q.realm, sub, 0) >= 0), true
}

func StringSliceKernel1(q Context, this, start heap.Value) (heap.Value, bool) {
	if !this.IsString() || !start.IsNumber() {
		return heap.Undefined, false
	}
	return SliceString(q, this, start.Number(), math.Inf(1)), true
}

func StringSliceKernel2(q Context, this, start, end heap.Value) (heap.Value, bool) {
	if !this.IsString() || !start.IsNumber() || !end.IsNumber() {
		return heap.Undefined, false
	}
	return SliceString(q, this, start.Number(), end.Number()), true
}

func StringSubstringKernel1(q Context, this, start heap.Value) (heap.Value, bool) {
	if !this.IsString() || !start.IsNumber() {
		return heap.Undefined, false
	}
	return SubstringOf(q, this, start.Number(), math.Inf(1)), true
}

func StringSubstringKernel2(q Context, this, start, end heap.Value) (heap.Value, bool) {
	if !this.IsString() || !start.IsNumber() || !end.IsNumber() {
		return heap.Undefined, false
	}
	return SubstringOf(q, this, start.Number(), end.Number()), true
}

// CodeUnitAt returns the code unit of the string s at the index i, or NaN when s has none there.
func CodeUnitAt(q Context, s heap.Value, i float64) heap.Value {
	if i < 0 || i >= float64(heap.RealmStringLength(q.realm, s)) {
		return heap.Number(math.NaN())
	}
	return heap.Number(float64(s.UnitAt(q.realm, int(i))))
}

// UnitStringAt returns the code unit of the string s at the index i as a string, or the empty
// string when s has none there.
func UnitStringAt(q Context, s heap.Value, i float64) heap.Value {
	if i < 0 || i >= float64(heap.RealmStringLength(q.realm, s)) {
		return q.newString("")
	}
	return q.unitString(s.UnitAt(q.realm, int(i)))
}

// SliceString returns the result of String.prototype.slice for the string s and the converted
// arguments start and end.
func SliceString(q Context, s heap.Value, start, end float64) heap.Value {
	n := heap.RealmStringLength(q.realm, s)
	from, to := numconv.RelativeIndex(start, n), numconv.RelativeIndex(end, n)
	if from >= to {
		return q.newString("")
	}
	return q.substring(s, from, to)
}

// SubstringOf returns the result of String.prototype.substring for the string s and the converted
// arguments start and end.
func SubstringOf(q Context, s heap.Value, start, end float64) heap.Value {
	n := heap.RealmStringLength(q.realm, s)
	from, to := numconv.RelativeIndex(max(start, 0), n), numconv.RelativeIndex(max(end, 0), n)
	if from > to {
		from, to = to, from
	}
	return q.substring(s, from, to)
}
