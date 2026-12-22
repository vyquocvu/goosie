// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// maxBigIntBits is the largest number of bits of the magnitude of a BigInt.
const maxBigIntBits = numconv.MaxBigIntBits

// CheckBigIntBits throws a RangeError when a BigInt result of n bits exceeds the limit.
func (cx *ExecutionContext) CheckBigIntBits(n int64) {
	if n > heap.SpaceMaxBigIntResultBits(cx.space) {
		cx.ThrowRangeError("maximum BigInt size exceeded")
	}
}

// NewBigInt returns i as a BigInt, throwing a RangeError when its magnitude exceeds the
// BigInt bit limit. The caller must not modify i afterward.
func (cx *ExecutionContext) NewBigInt(i *big.Int) heap.Value {
	cx.CheckBigIntBits(int64(i.BitLen()))
	if i.IsInt64() {
		return heap.BigIntFromInt64(i.Int64())
	}
	return heap.NewBigInt(cx, i)
}

// NewBigIntInt64 returns i as a BigInt, throwing a RangeError when its magnitude exceeds
// the BigInt bit limit.
func (cx *ExecutionContext) NewBigIntInt64(i int64) heap.Value {
	if heap.SpaceMaxBigIntResultBits(cx.space) < heap.MaxBigInt64Bits {
		mag := uint64(i)
		if i < 0 {
			mag = -mag
		}
		cx.CheckBigIntBits(int64(bits.Len64(mag)))
	}
	return heap.BigIntFromInt64(i)
}

// NewBigIntUint64 returns u as a BigInt, throwing a RangeError when its magnitude exceeds
// the BigInt bit limit.
func (cx *ExecutionContext) NewBigIntUint64(u uint64) heap.Value {
	cx.CheckBigIntBits(int64(bits.Len64(u)))
	if u <= math.MaxInt64 {
		return heap.BigIntFromInt64(int64(u))
	}
	return heap.NewBigInt(cx, new(big.Int).SetUint64(u))
}

// HostBigIntValue copies x into a BigInt value, panicking when its magnitude exceeds maxBigIntBits.
func HostBigIntValue(x *big.Int) heap.Value {
	if x.BitLen() > maxBigIntBits {
		panic(fmt.Sprintf("ekuma: ValueOf: BigInt of %d bits, more than %d", x.BitLen(), maxBigIntBits))
	}
	if x.IsInt64() {
		return heap.BigIntFromInt64(x.Int64())
	}
	return heap.NewBigInt(nil, new(big.Int).Set(x))
}

// HostBigInt copies x into a BigInt value. When throwOnOverflow is true, a value exceeding
// MaxBigIntResultBits throws a RangeError. Otherwise, a value exceeding maxBigIntBits panics.
func (cx *ExecutionContext) HostBigInt(x *big.Int, throwOnOverflow bool) heap.Value {
	if !throwOnOverflow {
		return HostBigIntValue(x)
	}
	cx.CheckBigIntBits(int64(x.BitLen()))
	if x.IsInt64() {
		return heap.BigIntFromInt64(x.Int64())
	}
	return heap.NewBigInt(cx, new(big.Int).Set(x))
}

const bigIntInlineWords = heap.BigIntInlineWords

func bigIntMagnitude(v heap.Value, buf *[64 / bits.UintSize]big.Word) (words []big.Word, negative bool) {
	if i, ok := v.BigInt64(); ok {
		if i == 0 {
			return nil, false
		}
		magnitude := uint64(i)
		if i < 0 {
			magnitude = -magnitude
		}
		buf[0] = big.Word(magnitude)
		if bits.UintSize == 32 && magnitude>>32 != 0 {
			buf[len(buf)-1] = big.Word(magnitude >> 32)
			return buf[:], i < 0
		}
		return buf[:1], i < 0
	}
	x := v.BigInt()
	return x.Bits(), x.Sign() < 0
}

func wordBitLen(words []big.Word) int64 {
	if len(words) == 0 {
		return 0
	}
	return int64(len(words)-1)*bits.UintSize + int64(bits.Len(uint(words[len(words)-1])))
}

func addWords(dst, x, y []big.Word) int {
	var carry uint
	for i, word := range y {
		sum, c := bits.Add(uint(x[i]), uint(word), carry)
		dst[i], carry = big.Word(sum), c
	}
	for i := len(y); i < len(x); i++ {
		sum, c := bits.Add(uint(x[i]), 0, carry)
		dst[i], carry = big.Word(sum), c
	}
	if carry != 0 {
		dst[len(x)] = big.Word(carry)
		return len(x) + 1
	}
	return len(x)
}

func compareWords(x, y []big.Word) int {
	if len(x) != len(y) {
		return len(x) - len(y)
	}
	for i, word := range slices.Backward(x) {
		if word < y[i] {
			return -1
		}
		if word > y[i] {
			return 1
		}
	}
	return 0
}

func subWords(dst, x, y []big.Word) int {
	var borrow uint
	for i, word := range y {
		diff, b := bits.Sub(uint(x[i]), uint(word), borrow)
		dst[i], borrow = big.Word(diff), b
	}
	for i := len(y); i < len(x); i++ {
		diff, b := bits.Sub(uint(x[i]), 0, borrow)
		dst[i], borrow = big.Word(diff), b
	}
	return significantWords(dst[:len(x)])
}

func mulWords(dst, x, y []big.Word) int {
	for i, a := range x {
		if a == 0 {
			continue
		}
		row := dst[i : i+len(y)+1]
		var carry uint
		for j, b := range y {
			hi, lo := bits.Mul(uint(a), uint(b))
			lo, c := bits.Add(lo, uint(row[j]), 0)
			lo, c2 := bits.Add(lo, carry, 0)
			row[j] = big.Word(lo)
			// A word product and two word addends fit in two words.
			carry = hi + c + c2
		}
		row[len(y)] = big.Word(carry)
	}
	return significantWords(dst[:len(x)+len(y)])
}

func significantWords(words []big.Word) int {
	n := len(words)
	for n > 0 && words[n-1] == 0 {
		n--
	}
	return n
}

// makeBigInt publishes a result with a normalized magnitude of up to bigIntInlineWords+1 words.
func (cx *ExecutionContext) makeBigInt(words []big.Word, negative bool) heap.Value {
	return cx.makeBigIntInto(words, negative, heap.Value{})
}

func (cx *ExecutionContext) makeBigIntInto(words []big.Word, negative bool, accumulator heap.Value) heap.Value {
	if int64(len(words))*bits.UintSize > heap.SpaceMaxBigIntResultBits(cx.space) {
		cx.CheckBigIntBits(wordBitLen(words))
	}
	if !accumulator.IsUndefined() {
		return heap.ValueAccumulateBigInt(accumulator, words, negative)
	}
	return heap.NewBigIntFromWords(words, negative)
}

func (cx *ExecutionContext) addBigInts(a, b heap.Value) heap.Value {
	return cx.addSubBigInts(a, b, false, false)
}

func (cx *ExecutionContext) subBigInts(a, b heap.Value) heap.Value {
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	return cx.addSubBigInts(a, b, true, false)
}

func (cx *ExecutionContext) addSubBigInts(a, b heap.Value, subtract, accumulate bool) heap.Value {
	var xBuf, yBuf [64 / bits.UintSize]big.Word
	x, xNegative := bigIntMagnitude(a, &xBuf)
	y, yNegative := bigIntMagnitude(b, &yBuf)
	if len(y) == 0 {
		cx.CheckBigIntBits(wordBitLen(x))
		if !accumulate {
			heap.ValueSeal(a)
		}
		return a
	}
	if len(x) == 0 && !subtract {
		cx.CheckBigIntBits(wordBitLen(y))
		heap.ValueSeal(b)
		return b
	}
	if max(len(x), len(y)) > bigIntInlineWords {
		if !subtract && heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		if max(len(x), len(y)) > poll.Interval {
			op := bytecode.OpAdd
			if subtract {
				op = bytecode.OpSub
			}
			return cx.linearBigInt(op, x, y, xNegative, yNegative)
		}
		z := new(big.Int)
		if subtract {
			z.Sub(a.BigInt(), b.BigInt())
		} else {
			z.Add(a.BigInt(), b.BigInt())
		}
		cx.CheckBigIntBits(int64(z.BitLen()))
		return heap.NewBigInt(cx, z)
	}

	var result [bigIntInlineWords + 1]big.Word
	n, negative := addSignedWords(result[:], x, y, xNegative, yNegative != subtract)
	var accumulator heap.Value
	if accumulate {
		accumulator = a
	}
	return cx.makeBigIntInto(result[:n], negative, accumulator)
}

func addSignedWords(dst, x, y []big.Word, xNegative, yNegative bool) (int, bool) {
	if xNegative == yNegative {
		if len(x) < len(y) {
			x, y = y, x
		}
		return addWords(dst, x, y), xNegative
	}
	switch c := compareWords(x, y); {
	case c == 0:
		return 0, false
	case c < 0:
		x, y, xNegative = y, x, yNegative
	}
	return subWords(dst, x, y), xNegative
}

func (cx *ExecutionContext) mulBigInts(a, b heap.Value) heap.Value {
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	var xBuf, yBuf [64 / bits.UintSize]big.Word
	x, xNegative := bigIntMagnitude(a, &xBuf)
	y, yNegative := bigIntMagnitude(b, &yBuf)
	if len(x) == 0 || len(y) == 0 {
		return heap.BigIntFromInt64(0)
	}
	if len(x)+len(y) > bigIntInlineWords {
		// The product has the sum of the bits of x and y, or one less.
		cx.CheckBigIntBits(wordBitLen(x) + wordBitLen(y) - 1)
		z := numconv.MulBigInt(cx, a.BigInt(), b.BigInt())
		cx.CheckBigIntBits(int64(z.BitLen()))
		return heap.NewBigInt(cx, z)
	}

	var result [bigIntInlineWords]big.Word
	n := mulWords(result[:], x, y)
	return cx.makeBigInt(result[:n], xNegative != yNegative)
}

// tryMulAddBigInts executes a multiply-add pair when all operands are BigInts and the
// operations fit in bounded scratch heap.
func (cx *ExecutionContext) tryMulAddBigInts(regs []heap.Value, code []bytecode.Instr, pc int) bool {
	mul, add := &code[pc], &code[pc+1]
	addend := add.C
	if addend == mul.A {
		addend = add.B
	}
	x, y, z := regs[mul.B], regs[mul.C], regs[addend]
	if !x.IsBigInt() || !y.IsBigInt() || !z.IsBigInt() || add.Accumulate() && add.A != addend {
		return false
	}
	cx.frames[len(cx.frames)-1].pc = pc + 1
	result, ok := cx.mulAddBigInts(x, y, z, pc+2, add.Accumulate())
	if ok {
		regs[add.A] = result
	}
	return ok
}

// mulAddBigInts computes a*b+c when both operations fit in bounded scratch heap.
// The caller has set the frame's PC for the multiplication.
func (cx *ExecutionContext) mulAddBigInts(a, b, c heap.Value, addPC int, accumulate bool) (heap.Value, bool) {
	var xBuf, yBuf, zBuf [64 / bits.UintSize]big.Word
	x, xNegative := bigIntMagnitude(a, &xBuf)
	y, yNegative := bigIntMagnitude(b, &yBuf)
	z, zNegative := bigIntMagnitude(c, &zBuf)
	hasProduct := len(x) != 0 && len(y) != 0
	if hasProduct && (len(x)+len(y) > bigIntInlineWords || len(z) > bigIntInlineWords) {
		return heap.Value{}, false
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	if !hasProduct {
		cx.frames[len(cx.frames)-1].pc = addPC
		cx.CheckBigIntBits(wordBitLen(z))
		if !accumulate {
			heap.ValueSeal(c)
		}
		return c, true
	}
	var product [bigIntInlineWords]big.Word
	n := mulWords(product[:], x, y)
	if int64(n)*bits.UintSize > heap.SpaceMaxBigIntResultBits(cx.space) {
		cx.CheckBigIntBits(wordBitLen(product[:n]))
	}
	cx.frames[len(cx.frames)-1].pc = addPC
	var sum [bigIntInlineWords + 1]big.Word
	n, negative := addSignedWords(sum[:], product[:n], z, xNegative != yNegative, zNegative)
	var accumulator heap.Value
	if accumulate {
		accumulator = c
	}
	return cx.makeBigIntInto(sum[:n], negative, accumulator), true
}

// BigIntToString implements BigInt::toString. It throws a RangeError when the result would be
// longer than MaxStringLength.
func (cx *ExecutionContext) BigIntToString(v heap.Value, radix int) wtf8.String {
	if i, ok := v.BigInt64(); ok {
		return wtf8.String(strconv.FormatInt(i, radix))
	}
	x := v.BigInt()
	n := x.BitLen()
	// In a power-of-two radix 2^k, x has ceil(BitLen(x)/k) digits. In any other radix, it has
	// more than (BitLen(x)-1)/log2(radix) digits.
	if bits.OnesCount(uint(radix)) == 1 {
		k := bits.TrailingZeros(uint(radix))
		var sign int
		if x.Sign() < 0 {
			sign = 1
		}
		if sign+(n+k-1)/k > limits.MaxStringLength {
			cx.ThrowRangeError("invalid string length")
		}
	} else if float64(n-1)/math.Log2(float64(radix)) > limits.MaxStringLength {
		cx.ThrowRangeError("invalid string length")
	}
	s := numconv.FormatBigInt(cx, x, radix)
	if len(s) > limits.MaxStringLength {
		cx.ThrowRangeError("invalid string length")
	}
	return s
}

// bigExpStepBits is the size in bits of a power above which numconv.ExpBigInt computes it.
const bigExpStepBits = 1 << 16
