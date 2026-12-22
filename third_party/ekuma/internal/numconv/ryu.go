// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv

import (
	"math"
	"math/bits"
)

// schubfachRop computes the round-to-odd of (cp * g) / 2^127 for cp < 2^60 and g = g1*2^64 + g0 < 2^126.
func schubfachRop(g1, g0, cp uint64) uint64 {
	x1, _ := bits.Mul64(g0, cp)
	y1, y0 := bits.Mul64(g1, cp)
	sum, carry := bits.Add64(y0, x1, 0)
	res := ((y1 + carry) << 1) | (sum >> 63)
	if sum&((1<<63)-1) != 0 {
		res |= 1
	}
	return res
}

// schubfach computes the shortest decimal representation (d, e) of the finite positive float64 f
// such that d * 10^e rounds back to f under IEEE 754 round-to-nearest-even.
func schubfach(f float64) (d uint64, e int) {
	u := math.Float64bits(f)
	mant := u & (1<<52 - 1)
	exp := int((u >> 52) & 0x7ff)

	var c uint64
	var q int
	if exp != 0 {
		c = mant | (1 << 52)
		q = exp - 1075
	} else {
		c = mant
		q = -1074
	}

	out := c & 1
	cb := c << 2
	cbr := cb + 2
	var cbl uint64
	var k int
	if mant != 0 || exp <= 1 {
		cbl = cb - 2
		k = (q * 315653) >> 20
	} else {
		cbl = cb - 1
		k = (q*315653 - 131008) >> 20
	}

	h := uint(q + ((-k * 1741647) >> 19) + 2)
	g := schubfachPow10[k-schubfachKMin]
	g1, g0 := g[0], g[1]

	vb := schubfachRop(g1, g0, cb<<h)
	vbl := schubfachRop(g1, g0, cbl<<h)
	vbr := schubfachRop(g1, g0, cbr<<h)

	s := vb >> 2
	if s >= 10 {
		sp := s / 10
		sp10 := sp * 10
		upin := vbl+out <= sp10<<2
		wpin := (sp10+10)<<2+out <= vbr
		if upin != wpin {
			if upin {
				d = sp
			} else {
				d = sp + 1
			}
			e = k + 1
			return stripTrailingZeros(d, e)
		}
	}

	t := s + 1
	uin := vbl+out <= s<<2
	win := t<<2+out <= vbr
	if uin != win {
		if uin {
			d = s
		} else {
			d = t
		}
	} else {
		cmp := int64(vb) - int64((s+t)<<1)
		if cmp < 0 || (cmp == 0 && s&1 == 0) {
			d = s
		} else {
			d = t
		}
	}
	e = k
	return stripTrailingZeros(d, e)
}

func stripTrailingZeros(d uint64, e int) (uint64, int) {
	if d%10 != 0 {
		return d, e
	}
	for d%100000000 == 0 {
		d /= 100000000
		e += 8
	}
	if d%10000 == 0 {
		d /= 10000
		e += 4
	}
	if d%100 == 0 {
		d /= 100
		e += 2
	}
	if d%10 == 0 {
		d /= 10
		e++
	}
	return d, e
}

// write4Digits writes the 4 decimal digits of v (0 <= v <= 9999) into buf[:4].
func write4Digits(buf []byte, v uint32) {
	hi := v / 100
	lo := v - hi*100
	buf[0], buf[1] = digitPairs[hi*2], digitPairs[hi*2+1]
	buf[2], buf[3] = digitPairs[lo*2], digitPairs[lo*2+1]
}

// formatDigitsU64 writes the decimal digits of d right-aligned into buf and returns the start index.
func formatDigitsU64(buf *[20]byte, d uint64) int {
	pos := 20
	for d >= 100000000 {
		q := d / 100000000
		rem := uint32(d - q*100000000)
		d = q
		hi := rem / 10000
		lo := rem - hi*10000
		pos -= 8
		write4Digits(buf[pos:pos+4], hi)
		write4Digits(buf[pos+4:pos+8], lo)
	}
	v := uint32(d)
	if v >= 10000 {
		hi := v / 10000
		lo := v - hi*10000
		pos -= 4
		write4Digits(buf[pos:pos+4], lo)
		v = hi
	}
	if v >= 100 {
		hi := v / 100
		lo := v - hi*100
		pos -= 2
		buf[pos], buf[pos+1] = digitPairs[lo*2], digitPairs[lo*2+1]
		v = hi
	}
	if v >= 10 {
		pos -= 2
		buf[pos], buf[pos+1] = digitPairs[v*2], digitPairs[v*2+1]
	} else {
		pos--
		buf[pos] = byte('0' + v)
	}
	return pos
}

// appendUintFast appends the base-10 representation of u to b.
func appendUintFast(b []byte, u uint64) []byte {
	if u < 10 {
		return append(b, byte('0'+u))
	}
	if u < 100 {
		return append(b, digitPairs[u*2], digitPairs[u*2+1])
	}
	var buf [20]byte
	start := formatDigitsU64(&buf, u)
	return append(b, buf[start:]...)
}

// appendSchubfach appends the ECMAScript Number::toString representation of finite nonzero n.
func appendSchubfach(dst []byte, n float64) []byte {
	if n < 0 {
		dst = append(dst, '-')
		n = -n
	}
	d, e := schubfach(n)
	var buf [20]byte
	start := formatDigitsU64(&buf, d)
	digits := buf[start:]
	k := len(digits)
	pos := e + k
	switch {
	case k <= pos && pos <= 21:
		dst = append(dst, digits...)
		if pos > k {
			dst = append(dst, "000000000000000000000"[:pos-k]...)
		}
		return dst
	case 0 < pos && pos < k:
		dst = append(dst, digits[:pos]...)
		dst = append(dst, '.')
		return append(dst, digits[pos:]...)
	case -6 < pos && pos <= 0:
		dst = append(dst, "0.0000000"[:2-pos]...)
		return append(dst, digits...)
	default:
		dst = append(dst, digits[0])
		if k > 1 {
			dst = append(dst, '.')
			dst = append(dst, digits[1:]...)
		}
		exp := pos - 1
		if exp < 0 {
			dst = append(dst, 'e', '-')
			exp = -exp
		} else {
			dst = append(dst, 'e', '+')
		}
		return appendUintFast(dst, uint64(exp))
	}
}

// appendSchubfachExp appends the ECMAScript 0-arg toExponential representation of finite n.
func appendSchubfachExp(dst []byte, n float64) []byte {
	if n == 0 {
		return append(dst, "0e+0"...)
	}
	if n < 0 {
		dst = append(dst, '-')
		n = -n
	}
	d, e := schubfach(n)
	var buf [20]byte
	start := formatDigitsU64(&buf, d)
	digits := buf[start:]
	k := len(digits)
	exp := e + k - 1
	dst = append(dst, digits[0])
	if k > 1 {
		dst = append(dst, '.')
		dst = append(dst, digits[1:]...)
	}
	if exp < 0 {
		dst = append(dst, 'e', '-')
		exp = -exp
	} else {
		dst = append(dst, 'e', '+')
	}
	return appendUintFast(dst, uint64(exp))
}
