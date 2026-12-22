// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv

import (
	"math"
	"math/big"
	"math/bits"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// parseLeafDigits is the number of digits up to which ParseBigInt converts digits of a radix
// other than a power of two in one step, and the number of digits between polls otherwise.
const parseLeafDigits = 1 << 13

// formatLeafBits is the size in bits up to which FormatBigInt converts an integer in one step.
const formatLeafBits = 1 << 15

// ParseBigInt returns the integer that the digits s denote in the radix, which is from 2 to 36.
// It reports false when s is empty or has a character other than such a digit. poller, which may
// be nil, is called between the steps of a long conversion and may stop it by panicking.
func ParseBigInt(poller poll.Poller, s string, radix int) (*big.Int, bool) {
	if !validDigits(poller, s, radix) {
		return nil, false
	}
	if bits.OnesCount(uint(radix)) == 1 {
		z := parsePow2Digits(poller, s, bits.TrailingZeros(uint(radix)))
		if z == nil {
			return nil, false
		}
		return z, true
	}
	if radix == 10 && len(s) <= 18 {
		var u uint64
		for i := 0; i < len(s); i++ {
			u = u*10 + uint64(s[i]-'0')
		}
		return new(big.Int).SetUint64(u), true
	}
	if len(s) <= parseLeafDigits {
		return new(big.Int).SetString(s, radix)
	}
	// pows[k] is radix to the power parseLeafDigits<<k.
	var pows []*big.Int
	return parseBigDigits(poller, s, radix, &pows), true
}

// validDigits reports whether s is a non-empty string of the digits of the radix. poller, which
// may be nil, is called now and then over a long s.
func validDigits(poller poll.Poller, s string, radix int) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if poller != nil && i%(1<<20) == 0 {
			poller.Poll()
		}
		if DigitValue(s[i]) >= radix {
			return false
		}
	}
	return true
}

// pow2WordCount returns the number of words of width wordBits needed to represent digitLen
// base-(2^shift) digits, or false if the slice length would exceed maxInt bytes / wordBytes.
func pow2WordCount(digitLen, shift, wordBits int, maxInt uint64) (int, bool) {
	if digitLen <= 0 {
		return 0, true
	}
	totalBits := uint64(digitLen)*uint64(shift) + uint64(wordBits) - 1
	words := totalBits / uint64(wordBits)
	maxWords := maxInt / uint64(wordBits/8)
	if words > maxWords {
		return 0, false
	}
	return int(words), true
}

// parsePow2Digits returns the integer that the valid digits s denote in the radix 2 to the
// power shift, or nil if the result cannot fit in a []big.Word slice.
func parsePow2Digits(poller poll.Poller, s string, shift int) *big.Int {
	s = s[skipZeros(poller, s, 0):]
	if s == "" {
		return new(big.Int)
	}
	wordCount, ok := pow2WordCount(len(s), shift, bits.UintSize, uint64(math.MaxInt))
	if !ok {
		return nil
	}
	words := make([]big.Word, wordCount)
	var w big.Word
	var n, wi int
	for i := len(s) - 1; i >= 0; i-- {
		if poller != nil && i%parseLeafDigits == 0 {
			poller.Poll()
		}
		d := big.Word(DigitValue(s[i]))
		w |= d << n
		n += shift
		if n >= bits.UintSize {
			words[wi] = w
			wi++
			n -= bits.UintSize
			// The bits of d above the word start the next word.
			w = d >> (shift - n)
		}
	}
	if n > 0 {
		words[wi] = w
	}
	return new(big.Int).SetBits(words)
}

// parseBigDigits returns the integer that the valid digits s denote in the radix.
func parseBigDigits(poller poll.Poller, s string, radix int, pows *[]*big.Int) *big.Int {
	if len(s) <= parseLeafDigits {
		z, _ := new(big.Int).SetString(s, radix)
		return z
	}
	k := 0
	for parseLeafDigits<<(k+1) < len(s) {
		k++
	}
	m := len(s) - parseLeafDigits<<k
	hi := parseBigDigits(poller, s[:m], radix, pows)
	lo := parseBigDigits(poller, s[m:], radix, pows)
	p := radixPower(poller, radix, parseLeafDigits, k, pows)
	if poller != nil {
		poller.Poll()
	}
	hi = MulBigInt(poller, hi, p)
	return hi.Add(hi, lo)
}

// radixPower returns radix to the power digits<<k, extending the table pows of such powers.
func radixPower(poller poll.Poller, radix, digits, k int, pows *[]*big.Int) *big.Int {
	for len(*pows) <= k {
		if poller != nil {
			poller.Poll()
		}
		var p *big.Int
		if len(*pows) == 0 {
			p = new(big.Int).Exp(big.NewInt(int64(radix)), big.NewInt(int64(digits)), nil)
		} else {
			q := (*pows)[len(*pows)-1]
			p = MulBigInt(poller, q, q)
		}
		*pows = append(*pows, p)
	}
	return (*pows)[k]
}

// FormatBigInt returns the digits of x in the radix, which is from 2 to 36, as
// [big.Int.Text] does. poller, which may be nil, is called between the steps of a long conversion
// and may stop it by panicking.
func FormatBigInt(poller poll.Poller, x *big.Int, radix int) wtf8.String {
	if x.BitLen() <= formatLeafBits {
		return wtf8.String(x.Text(radix))
	}
	if bits.OnesCount(uint(radix)) == 1 {
		return formatPow2Digits(poller, x, radix)
	}
	var sb strings.Builder
	size := int(float64(x.BitLen())/math.Log2(float64(radix))) + 2
	if x.Sign() < 0 {
		size++
	}
	sb.Grow(min(size, formatLeafBits))
	if x.Sign() < 0 {
		sb.WriteByte('-')
	}
	// radix to the power digits has at most formatLeafBits bits, so that a remainder of a
	// division by it is a leaf.
	digits := formatLeafBits / bits.Len(uint(radix-1))
	var pows, recips []*big.Int
	if poller != nil {
		poller.Poll()
	}
	formatBigDigits(poller, &sb, new(big.Int).Abs(x), radix, digits, 0, &pows, &recips)
	return wtf8.String(sb.String())
}

// formatPow2Digits formats chunks of whole words whose bit lengths are also whole radix digits.
func formatPow2Digits(poller poll.Poller, x *big.Int, radix int) wtf8.String {
	shift := bits.TrailingZeros(uint(radix))
	chunkWords := formatLeafBits / bits.UintSize / shift * shift
	width := chunkWords * bits.UintSize / shift
	words := x.Bits()
	var sb strings.Builder
	size := (x.BitLen() + shift - 1) / shift
	if x.Sign() < 0 {
		size++
	}
	sb.Grow(min(size, formatLeafBits))
	if x.Sign() < 0 {
		sb.WriteByte('-')
	}
	var chunk big.Int
	var digits []byte
	for end := len(words); end > 0; {
		start := (end - 1) / chunkWords * chunkWords
		digits = chunk.SetBits(words[start:end]).Append(digits[:0], radix)
		if end < len(words) {
			for range width - len(digits) {
				sb.WriteByte('0')
			}
		}
		sb.Write(digits)
		end = start
		if end > 0 {
			callPoll(poller)
		}
	}
	return wtf8.String(sb.String())
}

// formatBigDigits writes the digits of the non-negative x in the radix to sb, padded with zeros
// to width digits. pows[k] is radix to the power digits<<k, and recips[k], when it is not nil,
// its reciprocal.
func formatBigDigits(poller poll.Poller, sb *strings.Builder, x *big.Int, radix, digits, width int, pows, recips *[]*big.Int) {
	if x.BitLen() <= formatLeafBits {
		s := x.Text(radix)
		if x.Sign() == 0 {
			s = ""
		}
		for i := range width - len(s) {
			sb.WriteByte('0')
			if i%formatLeafBits == formatLeafBits-1 {
				callPoll(poller)
			}
		}
		sb.WriteString(s)
		return
	}
	// x is split at a power with a quarter to a half of its bits, so that the parts have about
	// the same size. The next power has about twice the bits of a power.
	k := 0
	p := radixPower(poller, radix, digits, 0, pows)
	for 4*p.BitLen() <= x.BitLen()+2 {
		k++
		p = radixPower(poller, radix, digits, k, pows)
	}
	if poller != nil {
		poller.Poll()
	}
	var hi, lo *big.Int
	if len(x.Bits()) <= 2*arithLeafWords {
		hi, lo = new(big.Int).QuoRem(x, p, new(big.Int))
	} else {
		for len(*recips) <= k {
			*recips = append(*recips, nil)
		}
		if (*recips)[k] == nil && len(p.Bits()) > arithLeafWords {
			(*recips)[k] = reciprocal(poller, p)
		}
		hi, lo = quoRemAbs(poller, x, p, (*recips)[k])
	}
	m := digits << k
	if width > 0 {
		width -= m
	}
	formatBigDigits(poller, sb, hi, radix, digits, width, pows, recips)
	formatBigDigits(poller, sb, lo, radix, digits, m, pows, recips)
}
