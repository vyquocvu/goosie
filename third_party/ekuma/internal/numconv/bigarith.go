// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// MaxBigIntBits is the largest number of bits of the magnitude of a BigInt.
const MaxBigIntBits = 1 << 30

// BigIntDigitsTooLarge reports whether the integer of the valid digits s in the radix, which is
// from 2 to 36, has more than MaxBigIntBits bits. poller, which may be nil, is called between the
// steps of a long check and may stop it by panicking.
func BigIntDigitsTooLarge(poller poll.Poller, s string, radix int) bool {
	s = s[skipZeros(poller, s, 0):]
	if s == "" {
		return false
	}
	if bits.OnesCount(uint(radix)) == 1 {
		k := bits.TrailingZeros(uint(radix))
		return pow2BitLenExceeds(len(s), k, DigitValue(s[0]), MaxBigIntBits)
	}
	// n digits have more than (n-1) log2(radix) and at most n log2(radix) bits. The margin of
	// a bit covers the rounding of the logarithm.
	l := math.Log2(float64(radix))
	switch {
	case float64(len(s)-1)*l > MaxBigIntBits+1:
		return true
	case float64(len(s))*l < MaxBigIntBits-1:
		return false
	}
	i, _ := ParseBigInt(poller, s, radix)
	return i.BitLen() > MaxBigIntBits
}

// pow2BitLenExceeds reports whether a base-(2^k) integer of n digits with non-zero leading digit
// lead has more than maxBits bits, without overflowing 32-bit int.
func pow2BitLenExceeds(n, k, lead, maxBits int) bool {
	if n <= 0 {
		return false
	}
	hi := int64(n - 1)
	if hi > int64(maxBits)/int64(k) {
		return true
	}
	return hi*int64(k)+int64(bits.Len(uint(lead))) > int64(maxBits)
}

// arithLeafWords is the size in words up to which MulBigInt multiplies, and QuoRemBigInt divides
// by, an integer in one step of math/big.
var arithLeafWords = (1 << 20) / bits.UintSize

// MulBigInt returns x × y. poller, which may be nil, is called between the steps of a long
// multiplication and may stop it by panicking.
func MulBigInt(poller poll.Poller, x, y *big.Int) *big.Int {
	if len(x.Bits()) <= arithLeafWords && len(y.Bits()) <= arithLeafWords {
		return new(big.Int).Mul(x, y)
	}
	z := mulAbs(poller, absOf(x), absOf(y))
	if x.Sign()*y.Sign() < 0 {
		z.Neg(z)
	}
	return z
}

// QuoRemBigInt returns the quotient truncated toward zero and the remainder of x / y as
// [big.Int.QuoRem] does, for y that is not zero. poller, which may be nil, is called between
// the steps of a long division and may stop it by panicking.
func QuoRemBigInt(poller poll.Poller, x, y *big.Int) (*big.Int, *big.Int) {
	if len(x.Bits()) <= 2*arithLeafWords {
		return new(big.Int).QuoRem(x, y, new(big.Int))
	}
	callPoll(poller)
	q, r := quoRemAbs(poller, absOf(x), absOf(y), nil)
	if x.Sign()*y.Sign() < 0 {
		q.Neg(q)
	}
	if x.Sign() < 0 {
		r.Neg(r)
	}
	return q, r
}

// PowBitLen returns an estimate of the bit length of a to the power of n, for |a| > 1 and
// n ≥ 0, saturated at [math.MaxInt64]. It is exact when a is a power of two and the result
// fits in int64. When the result is below 2^50, it is exact or at most two below; larger
// non-power-of-two results have float64 rounding error.
func PowBitLen(a *big.Int, n int64) int64 {
	l := int64(a.BitLen())
	if int64(a.TrailingZeroBits()) == l-1 {
		hi, lo := bits.Mul64(uint64(l-1), uint64(n))
		if hi != 0 || lo >= math.MaxInt64 {
			return math.MaxInt64
		}
		return int64(lo) + 1
	}
	// For products below 2^50, float64(n) is exact and the total error in float64(n)*lg is
	// below 1, so floor(float64(n)*lg) is between exact-2 and exact.
	w := a.Bits()
	k := max(0, len(w)-3)
	var top float64
	for i := len(w) - 1; i >= k; i-- {
		top = top*(1<<bits.UintSize) + float64(w[i])
	}
	lg := math.Log2(top) + float64(k*bits.UintSize)
	if p := math.Floor(float64(n) * lg); p >= 1<<63 {
		return math.MaxInt64
	} else {
		return int64(p)
	}
}

// LshBigInt sets z to x << n and returns z. The result must fit in memory.
func LshBigInt(poller poll.Poller, z, x *big.Int, n uint) *big.Int {
	words := x.Bits()
	offset, shift := n/bits.UintSize, n%bits.UintSize
	if uint(len(words))+offset <= poll.Interval {
		return z.Lsh(x, n)
	}
	if len(words) == 0 {
		return z.SetInt64(0)
	}
	callPoll(poller)
	negative := x.Sign() < 0
	out := make([]big.Word, offset+uint(len(words))+1)
	var carry big.Word
	var pacer poll.Pacer
	for i, w := range words {
		pacer.Step(poller)
		out[offset+uint(i)] = w<<shift | carry
		carry = w >> (bits.UintSize - shift)
	}
	out[len(out)-1] = carry
	z.SetBits(out)
	if negative {
		z.Neg(z)
	}
	return z
}

// RshBigInt sets z to x >> n and returns z.
func RshBigInt(poller poll.Poller, z, x *big.Int, n uint) *big.Int {
	words := x.Bits()
	if len(words) <= poll.Interval {
		return z.Rsh(x, n)
	}
	callPoll(poller)
	negative := x.Sign() < 0
	if n >= uint(x.BitLen()) {
		if negative {
			return z.SetInt64(-1)
		}
		return z.SetInt64(0)
	}
	offset, shift := n/bits.UintSize, n%bits.UintSize
	var pacer poll.Pacer
	var carry uint
	// Rounding a negative result down adds one to its magnitude if any
	// discarded bit is set.
	if negative {
		discarded := words[offset] << (bits.UintSize - shift)
		for _, w := range words[:offset] {
			pacer.Step(poller)
			discarded |= w
		}
		if discarded != 0 {
			carry = 1
		}
	}
	words = words[offset:]
	out := make([]big.Word, len(words)+1)
	for i, w := range words {
		pacer.Step(poller)
		v := w >> shift
		if i+1 < len(words) {
			v |= words[i+1] << (bits.UintSize - shift)
		}
		var sum uint
		sum, carry = bits.Add(uint(v), 0, carry)
		out[i] = big.Word(sum)
	}
	out[len(words)] = big.Word(carry)
	z.SetBits(out)
	if negative {
		z.Neg(z)
	}
	return z
}

// ExpBigInt sets r, which is not a, to a to the power of the non-negative n. poller, which may be
// nil, is called between the steps of a long exponentiation and may stop it by panicking.
func ExpBigInt(poller poll.Poller, r, a *big.Int, n int64) {
	if k := a.TrailingZeroBits(); a.BitLen() == int(k)+1 {
		// A power of two is a shift.
		LshBigInt(poller, r, bigOne, k*uint(n))
		if a.Sign() < 0 && n&1 != 0 {
			r.Neg(r)
		}
		return
	}
	r.SetInt64(1)
	for i := bits.Len64(uint64(n)) - 1; i >= 0; i-- {
		if poller != nil {
			poller.Poll()
		}
		r.Set(MulBigInt(poller, r, r))
		if n>>i&1 != 0 {
			r.Set(MulBigInt(poller, r, a))
		}
	}
}

// absOf returns the absolute value of x, which shares the magnitude of x.
func absOf(x *big.Int) *big.Int {
	return new(big.Int).SetBits(x.Bits())
}

// lowWords returns the integer of the n lowest words of the non-negative x, which shares them.
func lowWords(x *big.Int, n int) *big.Int {
	w := x.Bits()
	return new(big.Int).SetBits(w[:min(n, len(w))])
}

// highWords returns the integer of the words of the non-negative x above the n lowest ones,
// which shares them.
func highWords(x *big.Int, n int) *big.Int {
	w := x.Bits()
	return new(big.Int).SetBits(w[min(n, len(w)):])
}

// mulAbs returns x × y for the non-negative x and y. The steps of math/big that it takes
// multiply integers of at most arithLeafWords words.
func mulAbs(poller poll.Poller, x, y *big.Int) *big.Int {
	nx, ny := len(x.Bits()), len(y.Bits())
	if nx < ny {
		x, y, nx, ny = y, x, ny, nx
	}
	if ny == 0 {
		return new(big.Int)
	}
	if nx <= arithLeafWords {
		return new(big.Int).Mul(x, y)
	}
	if poller != nil {
		poller.Poll()
	}
	k := nx / 2
	x0, x1 := lowWords(x, k), highWords(x, k)
	shift := uint(k * bits.UintSize)
	if ny <= k {
		// x1 y 2^shift + x0 y.
		z := mulAbs(poller, x1, y)
		LshBigInt(poller, z, z, shift)
		return z.Add(z, mulAbs(poller, x0, y))
	}
	// Karatsuba: z2 2^(2 shift) + (z1 - z2 - z0) 2^shift + z0.
	y0, y1 := lowWords(y, k), highWords(y, k)
	z0 := mulAbs(poller, x0, y0)
	z2 := mulAbs(poller, x1, y1)
	z1 := mulAbs(poller, new(big.Int).Add(x0, x1), new(big.Int).Add(y0, y1))
	z1.Sub(z1, z0)
	z1.Sub(z1, z2)
	LshBigInt(poller, z2, z2, 2*shift)
	LshBigInt(poller, z1, z1, shift)
	z2.Add(z2, z1)
	return z2.Add(z2, z0)
}

var bigOne = big.NewInt(1)

// pow2 returns 2 to the power of n.
func pow2(poller poll.Poller, n uint) *big.Int {
	return LshBigInt(poller, new(big.Int), bigOne, n)
}

// reciprocal returns ⌊2^(2m) / y⌋ for the positive y of m bits.
func reciprocal(poller poll.Poller, y *big.Int) *big.Int {
	m := y.BitLen()
	r := approxReciprocal(poller, y)
	t := new(big.Int).Sub(pow2(poller, 2*uint(m)), mulAbs(poller, y, r))
	for t.Sign() < 0 {
		callPoll(poller)
		r.Sub(r, bigOne)
		t.Add(t, y)
	}
	for t.Cmp(y) >= 0 {
		callPoll(poller)
		r.Add(r, bigOne)
		t.Sub(t, y)
	}
	return r
}

// approxReciprocal returns ⌊2^(2m) / y⌋ give or take a few units for the positive y of m bits.
func approxReciprocal(poller poll.Poller, y *big.Int) *big.Int {
	m := y.BitLen()
	if len(y.Bits()) <= arithLeafWords {
		return new(big.Int).Quo(pow2(poller, 2*uint(m)), y)
	}
	if poller != nil {
		poller.Poll()
	}
	// Let R = 2^(2m)/y. Inductively the recursive result is within 2 of the
	// exact reciprocal at h bits. Dropping the low bits of y costs less than
	// 4 more units there, since the top h bits are at least 2^(h-1).
	// Thus |r-R| < 6*2^(m-h) after scaling. The exact Newton step misses R
	// by (r-R)^2/R < 36/128 since 2h-m >= 7 for either parity of m.
	h := m/2 + 4
	r := approxReciprocal(poller, RshBigInt(poller, new(big.Int), y, uint(m-h)))
	LshBigInt(poller, r, r, uint(m-h))
	e := new(big.Int).Sub(pow2(poller, 2*uint(m)), mulAbs(poller, y, r))
	// Since |e| < 6*2^(2m-h) and r < 3*2^m, truncating r and e changes
	// r*e/2^(2m) by less than 6/32 + 3/16. Even after rounding down
	// the correction, the total error stays below 2.
	sr, se := uint(h-5), uint(m-4)
	d := MulBigInt(poller, RshBigInt(poller, new(big.Int), r, sr), RshBigInt(poller, e, e, se))
	return r.Add(r, RshBigInt(poller, d, d, 2*uint(m)-sr-se))
}

// quoRemAbs returns the quotient and the remainder of x / y for the non-negative x and the
// positive y. recip is reciprocal(y), or nil for quoRemAbs to compute it when it needs it. It
// divides in the base 2^c by digits of c bits, so that a step of math/big
// divides an integer of about twice the size of y, or at most twice arithLeafWords words.
func quoRemAbs(poller poll.Poller, x, y, recip *big.Int) (*big.Int, *big.Int) {
	if x.CmpAbs(y) < 0 {
		return new(big.Int), new(big.Int).Set(x)
	}
	// The digits are whole words, and a digit with a remainder below y is below y 2^c.
	nw := max(len(y.Bits())-1, arithLeafWords)
	m := y.BitLen()
	if len(y.Bits()) <= arithLeafWords {
		recip = nil
	} else if recip == nil {
		recip = reciprocal(poller, y)
	}
	xw := x.Bits()
	qw := make([]big.Word, len(xw))
	r := new(big.Int)
	c := uint(nw * bits.UintSize)
	for hi := len(xw); hi > 0; {
		if poller != nil {
			poller.Poll()
		}
		lo := max(hi-nw, 0)
		if hi-lo < nw {
			// The bottom digit is narrower.
			LshBigInt(poller, r, r, uint((hi-lo)*bits.UintSize))
		} else {
			LshBigInt(poller, r, r, c)
		}
		r.Add(r, new(big.Int).SetBits(xw[lo:hi]))
		var q *big.Int
		if recip == nil {
			q, r = new(big.Int).QuoRem(r, y, new(big.Int))
		} else {
			q, r = quoRemRecip(poller, r, y, recip, m)
		}
		copy(qw[lo:hi], q.Bits())
		hi = lo
	}
	return new(big.Int).SetBits(qw), r
}

// quoRemRecip returns the quotient and the remainder of n / y for the non-negative n below
// 2^(2m), where m is the number of bits of y and recip is ⌊2^(2m) / y⌋.
func quoRemRecip(poller poll.Poller, n, y, recip *big.Int, m int) (*big.Int, *big.Int) {
	// The low m-1 bits of n change the estimate by less than a unit.
	q := mulAbs(poller, RshBigInt(poller, new(big.Int), n, uint(m-1)), recip)
	RshBigInt(poller, q, q, uint(m+1))
	r := new(big.Int).Sub(n, mulAbs(poller, q, y))
	for r.Sign() < 0 {
		q.Sub(q, bigOne)
		r.Add(r, y)
	}
	for r.Cmp(y) >= 0 {
		q.Add(q, bigOne)
		r.Sub(r, y)
	}
	return q, r
}
