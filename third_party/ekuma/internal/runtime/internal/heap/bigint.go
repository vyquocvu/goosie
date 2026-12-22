// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"math/big"
	"math/bits"
	"slices"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// bigIntObject is the allocation behind every KindBigInt object except bigInt64Object.
type bigIntObject struct {
	plainObject
	integer big.Int
}

const (
	_ = -uint(unsafe.Offsetof(bigIntObject{}.Object))
	_ = -uint(unsafe.Sizeof(bigIntObject{}) ^ (unsafe.Sizeof(Object{}) + unsafe.Sizeof(big.Int{})))
)

func (o *bigIntObject) init(words []big.Word, negative bool) Value {
	o.kind = KindBigInt
	setBigIntWords(&o.integer, words, negative)
	return Value{o: o.plainObject.init()}
}

func setBigIntWords(i *big.Int, words []big.Word, negative bool) {
	i.SetBits(words)
	if negative {
		i.Neg(i)
	}
}

func (o *Object) heapBigInt() *big.Int {
	if o == nil || o.kind != KindBigInt || o == bigInt64Object {
		panic("storage: expected a heap BigInt")
	}
	return &(*bigIntObject)(unsafe.Pointer(o)).integer
}

// BigInt returns the BigInt v, which must not be modified.
func (v Value) BigInt() *big.Int {
	if i, ok := v.BigInt64(); ok {
		return big.NewInt(i)
	}
	return v.o.heapBigInt()
}

// maxSpareBigIntWords is the number of unused words of storage that NewBigInt keeps with a
// magnitude however short it is.
const maxSpareBigIntWords = 8

// NewBigInt returns the BigInt i, which must not be modified afterward.
func NewBigInt(p poll.Poller, i *big.Int) Value {
	if i.IsInt64() {
		return BigIntFromInt64(i.Int64())
	}
	words, negative := i.Bits(), i.Sign() < 0
	// math/big gives a result a few spare words, and sizes the storage of some results, such as
	// the difference of two close integers, for their operands. A magnitude that uses less than
	// a quarter of its storage is copied, so that it does not keep the storage alive.
	if unused := cap(words) - len(words); unused > max(3*len(words), maxSpareBigIntWords) {
		if len(words) <= BigIntInlineWords+1 {
			return NewBigIntFromWords(words, negative)
		}
		words = poll.ShrinkSlice(p, words, maxSpareBigIntWords)
	}
	return (&bigIntObject{}).init(words, negative)
}

// MaxBigInt64Bits is the largest magnitude bit length of a BigInt stored in an int64
// (math.MinInt64 has magnitude 2^63, which is 64 bits).
const MaxBigInt64Bits = 64

// BigIntInlineWords is the word count up to which arithmetic uses a bounded scratch buffer.
const BigIntInlineWords = 512 / bits.UintSize

func bigIntFromWords64(words []big.Word, negative bool) (Value, bool) {
	n := len(words)
	if n == 0 {
		return BigIntFromInt64(0), true
	}
	if n <= 64/bits.UintSize {
		magnitude := uint64(words[0])
		if bits.UintSize == 32 && n == 2 {
			magnitude |= uint64(words[1]) << 32
		}
		if negative && magnitude <= 1<<63 {
			return BigIntFromInt64(int64(-magnitude)), true
		}
		if !negative && magnitude <= math.MaxInt64 {
			return BigIntFromInt64(int64(magnitude)), true
		}
	}
	return Value{}, false
}

// NewBigIntFromWords copies a normalized magnitude of up to [BigIntInlineWords]+1 words.
func NewBigIntFromWords(words []big.Word, negative bool) Value {
	if v, ok := bigIntFromWords64(words, negative); ok {
		return v
	}
	o, magnitude := newBigIntObject(len(words))
	magnitude = slices.Clip(magnitude)
	copy(magnitude, words)
	return o.init(magnitude, negative)
}

// newBigIntObject allocates a BigInt object with room for a magnitude of n words, at most
// [BigIntInlineWords]+1, and returns a magnitude of n words in that room.
func newBigIntObject(n int) (*bigIntObject, []big.Word) {
	switch {
	case n <= 192/bits.UintSize:
		result := &struct {
			bigIntObject
			words [192 / bits.UintSize]big.Word
		}{}
		return &result.bigIntObject, result.words[:n]
	case n <= 320/bits.UintSize:
		result := &struct {
			bigIntObject
			words [320 / bits.UintSize]big.Word
		}{}
		return &result.bigIntObject, result.words[:n]
	default:
		result := &struct {
			bigIntObject
			words [BigIntInlineWords + 1]big.Word
		}{}
		return &result.bigIntObject, result.words[:n]
	}
}

// ValueAccumulateBigInt returns the BigInt with the given sign and normalized magnitude of up to
// [BigIntInlineWords]+1 words, reusing v if its caller owns it exclusively.
func ValueAccumulateBigInt(v Value, words []big.Word, negative bool) Value {
	if result, ok := bigIntFromWords64(words, negative); ok {
		return result
	}
	if v.o.flags&objExclusive != 0 {
		i := v.o.heapBigInt()
		// Exclusive BigInts retain the capacity of their own backing array across updates.
		if room := i.Bits(); cap(room) >= len(words) {
			magnitude := room[:len(words)]
			copy(magnitude, words)
			setBigIntWords(i, magnitude, negative)
			return v
		}
	}
	o, magnitude := newBigIntObject(len(words))
	copy(magnitude, words)
	o.flags = objExclusive
	return o.init(magnitude, negative)
}

// Add64 returns x + y, and reports whether it does not overflow.
func Add64(x, y int64) (int64, bool) {
	s := x + y
	return s, (s > x) == (y > 0)
}

// Sub64 returns x - y, and reports whether it does not overflow.
func Sub64(x, y int64) (int64, bool) {
	d := x - y
	return d, (d < x) == (y > 0)
}

// mul64 returns x * y, and reports whether it does not overflow.
func mul64(x, y int64) (int64, bool) {
	hi, lo := bits.Mul64(uint64(x), uint64(y))
	// The unsigned product of the two's complements exceeds the signed one by y·2⁶⁴ when x is
	// negative and by x·2⁶⁴ when y is negative.
	hi -= uint64(x>>63)&uint64(y) + uint64(y>>63)&uint64(x)
	p := int64(lo)
	return p, hi == uint64(p>>63)
}

// BigIntOp identifies a binary BigInt arithmetic or bitwise operation.
type BigIntOp uint8

const (
	BigIntSub BigIntOp = iota
	BigIntMul
	BigIntDiv
	BigIntMod
	BigIntExp
	BigIntBitOr
	BigIntBitAnd
	BigIntBitXor
	BigIntShl
	BigIntShr
)

// ArithBigInt64 is ExecutionContext.arith for two BigInts that fit in an int64. It reports false
// when the result does not fit in an int64 or the operation throws.
func ArithBigInt64(op BigIntOp, x, y int64) (Value, bool) {
	var r int64
	ok := true
	switch op {
	case BigIntSub:
		r, ok = Sub64(x, y)
	case BigIntMul:
		r, ok = mul64(x, y)
	case BigIntDiv:
		if y == 0 || y == -1 && x == math.MinInt64 {
			return Value{}, false
		}
		r = x / y
	case BigIntMod:
		if y == 0 {
			return Value{}, false
		}
		r = x % y
	case BigIntExp:
		if y < 0 {
			return Value{}, false
		}
		r = 1
		for b := x; ; {
			if y&1 != 0 {
				if r, ok = mul64(r, b); !ok {
					return Value{}, false
				}
			}
			if y >>= 1; y == 0 {
				break
			}
			if b, ok = mul64(b, b); !ok {
				return Value{}, false
			}
		}
	case BigIntBitOr:
		r = x | y
	case BigIntBitAnd:
		r = x & y
	case BigIntBitXor:
		r = x ^ y
	case BigIntShl, BigIntShr:
		if op == BigIntShr {
			if y == math.MinInt64 {
				return Value{}, false
			}
			y = -y
		}
		switch {
		case y >= 0:
			if y >= 64 {
				return Value{}, false
			}
			r = x << y
			ok = r>>y == x
		case y <= -64:
			r = x >> 63
		default:
			r = x >> -y
		}
	default:
		return Value{}, false
	}
	if !ok {
		return Value{}, false
	}
	return BigIntFromInt64(r), true
}
