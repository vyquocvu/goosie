// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"encoding/binary"
	"math"
	"math/big"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/numconv"
)

// This file holds the encoding of elements in the bytes of buffers.
// Elements are stored in little-endian byte order on every platform.

// ElementBits returns the encoding of the numeric value v as an element of the type t.
// v must be a BigInt for a BigInt type and a number otherwise.
func ElementBits(t element.Type, v Value) uint64 {
	if t.IsBigInt() {
		if i, ok := v.BigInt64(); ok {
			return uint64(i)
		}
		return element.EncodeBigInt(v.BigInt())
	}
	return element.EncodeNumber(t, v.n)
}

// SpaceElementFromBits decodes x and reports whether the result fits the BigInt limit.
func SpaceElementFromBits(sp *Space, t element.Type, x uint64) (Value, bool) {
	if !t.IsBigInt() {
		return Number(element.DecodeNumber(t, x)), true
	}
	if SpaceMaxBigIntResultBits(sp) < MaxBigInt64Bits {
		mag := x
		if t == element.BigInt64 && int64(x) < 0 {
			mag = -x
		}
		if int64(bits.Len64(mag)) > SpaceMaxBigIntResultBits(sp) {
			return Undefined, false
		}
	}
	if t == element.BigInt64 || x <= math.MaxInt64 {
		return BigIntFromInt64(int64(x)), true
	}
	return NewBigInt(&sp.Poller, new(big.Int).SetUint64(x)), true
}

// SetValueInBuffer implements SetValueInBuffer for the bytes b, which hold at least one element of the type t.
// v must be a BigInt for a BigInt type and a number otherwise.
func SetValueInBuffer(b []byte, t element.Type, v Value, littleEndian bool) {
	element.StoreEndian(b, t, ElementBits(t, v), littleEndian)
}

// SpaceElementFromBytes decodes the first element of b and reports whether it fits the BigInt limit.
func SpaceElementFromBytes(sp *Space, t element.Type, b []byte) (Value, bool) {
	switch t {
	case element.Int8:
		return Number(float64(int8(b[0]))), true
	case element.Uint8, element.Uint8Clamped:
		return Number(float64(b[0])), true
	case element.Int16:
		return Number(float64(int16(binary.LittleEndian.Uint16(b)))), true
	case element.Uint16:
		return Number(float64(binary.LittleEndian.Uint16(b))), true
	case element.Int32:
		return Number(float64(int32(binary.LittleEndian.Uint32(b)))), true
	case element.Uint32:
		return Number(float64(binary.LittleEndian.Uint32(b))), true
	case element.Float16:
		return Number(numconv.Float16FromBits(binary.LittleEndian.Uint16(b))), true
	case element.Float32:
		return Number(float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))), true
	case element.Float64:
		return Number(math.Float64frombits(binary.LittleEndian.Uint64(b))), true
	}
	return SpaceElementFromBits(sp, t, binary.LittleEndian.Uint64(b))
}
