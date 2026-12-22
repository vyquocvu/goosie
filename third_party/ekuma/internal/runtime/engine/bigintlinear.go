// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math/big"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// signedWords streams two's complement words from least to most significant.
type signedWords struct {
	magnitude []big.Word
	negative  bool
	borrow    uint
}

func (s *signedWords) word(i int) uint {
	var x uint
	if i < len(s.magnitude) {
		x = uint(s.magnitude[i])
	}
	if !s.negative {
		return x
	}
	x, s.borrow = bits.Sub(0, x, s.borrow)
	return x
}

func (cx *ExecutionContext) linearBigInt(op bytecode.Opcode, x, y []big.Word, xNegative, yNegative bool) heap.Value {
	cx.Poll()
	a := signedWords{
		magnitude: x,
		negative:  xNegative,
	}
	b := signedWords{
		magnitude: y,
		negative:  yNegative,
	}
	// One sign extension word covers the carry or borrow of a sum or difference.
	z := make([]big.Word, max(len(x), len(y))+1)
	var carry uint
	for i := range len(z) {
		cx.PollAt(int64(i))
		u, v := a.word(i), b.word(i)
		var w uint
		switch op {
		case bytecode.OpAdd:
			w, carry = bits.Add(u, v, carry)
		case bytecode.OpSub:
			w, carry = bits.Sub(u, v, carry)
		case bytecode.OpBitAnd:
			w = u & v
		case bytecode.OpBitOr:
			w = u | v
		case bytecode.OpBitXor:
			w = u ^ v
		case bytecode.OpBitNot:
			w = ^u
		default:
			panic("engine: invalid linear BigInt operation")
		}
		z[i] = big.Word(w)
	}
	return cx.fromSignedWords(z)
}

func (cx *ExecutionContext) fromSignedWords(z []big.Word) heap.Value {
	words := signedWords{
		magnitude: z,
		negative:  int(z[len(z)-1]) < 0,
	}
	var n int
	for i := range len(z) {
		cx.PollAt(int64(i))
		z[i] = big.Word(words.word(i))
		if z[i] != 0 {
			n = i + 1
		}
	}
	z = z[:n]
	r := new(big.Int).SetBits(z)
	if words.negative {
		r.Neg(r)
	}
	return cx.NewBigInt(r)
}

func (cx *ExecutionContext) shiftBigInt(a, b *big.Int, right bool) heap.Value {
	if a.Sign() == 0 {
		return cx.NewBigIntInt64(0)
	}
	if b.Sign() < 0 {
		right = !right
	}
	// The largest permitted shift fits in an int on every target.
	if !b.IsInt64() || b.Int64() > maxBigIntBits || b.Int64() < -maxBigIntBits {
		if !right {
			cx.ThrowRangeError("maximum BigInt size exceeded")
		}
		if a.Sign() < 0 {
			return cx.NewBigIntInt64(-1)
		}
		return cx.NewBigIntInt64(0)
	}
	n := int(b.Int64())
	if n < 0 {
		n = -n
	}
	if right && n >= a.BitLen() {
		if a.Sign() < 0 {
			return cx.NewBigIntInt64(-1)
		}
		return cx.NewBigIntInt64(0)
	}
	if !right {
		cx.CheckBigIntBits(int64(a.BitLen()) + int64(n))
	}
	if right {
		return cx.NewBigInt(numconv.RshBigInt(cx, new(big.Int), a, uint(n)))
	}
	return cx.NewBigInt(numconv.LshBigInt(cx, new(big.Int), a, uint(n)))
}
