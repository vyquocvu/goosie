// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package numconv implements the conversions between JavaScript numbers and strings,
// the integer and binary16 conversions of numbers, and arithmetic of numbers and BigInts.
package numconv

import (
	"cmp"
	"errors"
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// MaxSafeInteger is 2**53 - 1.
const MaxSafeInteger = 1<<53 - 1

// NumberToString implements Number::toString for radix 10.
func NumberToString(n float64) wtf8.String {
	if i := int64(n); float64(i) == n && i > -1e15 && i < 1e15 {
		// This also turns -0 into "0".
		return wtf8.String(strconv.FormatInt(i, 10))
	}
	var buf [32]byte
	return wtf8.String(AppendNumber(buf[:0], n))
}

// AppendNumber appends the result of Number::toString for radix 10 to dst.
func AppendNumber(dst []byte, n float64) []byte {
	if i := int64(n); float64(i) == n && i > -MaxSafeInteger && i < MaxSafeInteger {
		if i < 0 {
			dst = append(dst, '-')
			return appendUintFast(dst, uint64(-i))
		}
		return appendUintFast(dst, uint64(i))
	}
	switch {
	case n != n:
		return append(dst, "NaN"...)
	case math.IsInf(n, 1):
		return append(dst, "Infinity"...)
	case math.IsInf(n, -1):
		return append(dst, "-Infinity"...)
	}
	return appendSchubfach(dst, n)
}

// DigitValue returns the base-36 value of an ASCII digit (0-9) or letter (A-Z or a-z).
// It returns 36 for any other byte.
func DigitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return 36
}

// ParseRadixDigits returns the value of s, which consists of digits of the given radix,
// rounded to the nearest number. ok is false when s is empty or has another character. poller is
// as for [StringToNumber].
func ParseRadixDigits(poller poll.Poller, s string, radix int) (f float64, ok bool) {
	if s == "" {
		return 0, false
	}
	s = s[skipZeros(poller, s, 0):]
	var n uint64
	var i int
	for ; i < len(s); i++ {
		d := DigitValue(s[i])
		if d >= radix {
			return 0, false
		}
		if n > (1<<53)/uint64(radix) {
			break
		}
		n = n*uint64(radix) + uint64(d)
	}
	if i == len(s) {
		return float64(n), true
	}
	if skipRadixDigits(poller, s, i, radix) != len(s) {
		return 0, false
	}
	// A value of at least 2^1025 is beyond the numbers.
	if float64(len(s)-1)*math.Log2(float64(radix)) > 1025 {
		return math.Inf(1), true
	}
	b, ok := ParseBigInt(poller, s, radix)
	if !ok {
		return 0, false
	}
	f, _ = new(big.Float).SetInt(b).Float64()
	return f, true
}

// isDecimalLiteral reports whether s matches StrUnsignedDecimalLiteral, other than Infinity.
// poller is called between the steps of a long s.
func isDecimalLiteral(poller poll.Poller, s string) bool {
	i := skipRadixDigits(poller, s, 0, 10)
	digits := i
	if i < len(s) && s[i] == '.' {
		j := skipRadixDigits(poller, s, i+1, 10)
		digits += j - i - 1
		i = j
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		i = skipRadixDigits(poller, s, i, 10)
		if i == start {
			return false
		}
	}
	return i == len(s)
}

// exactPow10 holds the 23 powers of ten that are exact in IEEE 754 binary64 (10**0..10**22).
var exactPow10 = [23]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7,
	1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15,
	1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22,
}

// parseClingerFast parses a short ASCII decimal/exponent literal in a single pass when
// the conversion is guaranteed to be exact with a single IEEE 754 rounding.
func parseClingerFast(str wtf8.String) (float64, bool) {
	n := len(str)
	if n == 0 || n > 32 {
		return 0, false
	}
	i := 0
	neg := false
	switch str[0] {
	case '-':
		neg = true
		i = 1
	case '+':
		i = 1
	}
	var mant uint64
	digits := 0
	for i < n {
		c := str[i]
		if c < '0' || c > '9' {
			break
		}
		d := uint64(c - '0')
		if mant > (MaxSafeInteger-d)/10 {
			return 0, false
		}
		mant = mant*10 + d
		digits++
		i++
	}
	frac := 0
	if i < n && str[i] == '.' {
		i++
		for i < n {
			c := str[i]
			if c < '0' || c > '9' {
				break
			}
			d := uint64(c - '0')
			if mant > (MaxSafeInteger-d)/10 {
				return 0, false
			}
			mant = mant*10 + d
			digits++
			frac++
			i++
		}
	}
	if digits == 0 {
		return 0, false
	}
	exp := 0
	if i < n && (str[i] == 'e' || str[i] == 'E') {
		i++
		expNeg := false
		if i < n {
			if str[i] == '-' {
				expNeg = true
				i++
			} else if str[i] == '+' {
				i++
			}
		}
		expDigits := 0
		for i < n {
			c := str[i]
			if c < '0' || c > '9' {
				break
			}
			if exp < 1000 {
				exp = exp*10 + int(c-'0')
			}
			expDigits++
			i++
		}
		if expDigits == 0 {
			return 0, false
		}
		if expNeg {
			exp = -exp
		}
	}
	if i != n {
		return 0, false
	}
	if mant == 0 {
		f := 0.0
		if neg {
			f = -f
		}
		return f, true
	}
	exp10 := exp - frac
	var f float64
	switch {
	case exp10 == 0:
		f = float64(mant)
	case exp10 > 0 && exp10 <= 22:
		f = float64(mant) * exactPow10[exp10]
	case exp10 > 22:
		for exp10 > 22 && mant <= MaxSafeInteger/10 {
			mant *= 10
			exp10--
		}
		if exp10 > 22 {
			return 0, false
		}
		f = float64(mant) * exactPow10[exp10]
	case exp10 >= -22:
		f = float64(mant) / exactPow10[-exp10]
	default:
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

// StringToNumber implements StringToNumber. poller, which may be nil, is called now and then during
// the conversion of a long string, and may stop it by panicking.
func StringToNumber(poller poll.Poller, str wtf8.String) float64 {
	if len(str) == 0 {
		return 0
	}
	if f, ok := parseClingerFast(str); ok {
		return f
	}

	s := string(trimWhiteSpace(poller, str, true, true))
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' {
		radix := 0
		switch s[1] {
		case 'x', 'X':
			radix = 16
		case 'o', 'O':
			radix = 8
		case 'b', 'B':
			radix = 2
		}
		if radix != 0 {
			f, ok := ParseRadixDigits(poller, s[2:], radix)
			if !ok {
				return math.NaN()
			}
			return f
		}
	}
	u := s
	if u[0] == '+' || u[0] == '-' {
		u = u[1:]
	}
	if u == "Infinity" {
		if s[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	if !isDecimalLiteral(poller, u) {
		return math.NaN()
	}
	return ParseDecimal(poller, s)
}

// NumberToRadixString implements Number::toString for a radix other than 10.
func NumberToRadixString(n float64, radix int) wtf8.String {
	switch {
	case n != n:
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	if n < 0 {
		return "-" + NumberToRadixString(-n, radix)
	}
	if n <= MaxSafeInteger && math.Trunc(n) == n {
		return wtf8.String(strconv.FormatUint(uint64(n), radix))
	}
	if radix&(radix-1) == 0 {
		return formatPow2Radix(n, radix)
	}
	if s, ok := formatSmallRadix(n, radix); ok {
		return s
	}
	digits, exponent := shortestRadixDigits(n, radix)
	if exponent >= 0 {
		return wtf8.String(digits + strings.Repeat("0", exponent))
	}
	point := len(digits) + exponent
	if point <= 0 {
		return wtf8.String("0." + strings.Repeat("0", -point) + digits)
	}
	return wtf8.String(digits[:point] + "." + digits[point:])
}

const radixDigits = "0123456789abcdefghijklmnopqrstuvwxyz"

// formatPow2Radix formats a positive finite non-zero float64 in a power-of-two radix (2, 4, 8, 16, 32).
func formatPow2Radix(n float64, radix int) wtf8.String {
	shift := bits.TrailingZeros(uint(radix))
	mask := uint64(radix - 1)
	b := math.Float64bits(n)
	expBits := int((b >> 52) & 0x7ff)
	mant := b & (1<<52 - 1)
	var exp int
	var sig uint64
	if expBits == 0 {
		exp = -1074
		sig = mant
	} else {
		exp = expBits - 1075
		sig = (1 << 52) | mant
	}
	tz := bits.TrailingZeros64(sig)
	sig >>= tz
	exp += tz

	rem := exp % shift
	if rem < 0 {
		rem += shift
	}
	sig <<= rem
	digitExp := (exp - rem) / shift

	var d [64]byte
	pos := len(d)
	for sig > 0 {
		pos--
		d[pos] = radixDigits[sig&mask]
		sig >>= shift
	}
	digits := d[pos:]
	if digitExp >= 0 {
		total := len(digits) + digitExp
		var stack [128]byte
		var out []byte
		if total <= len(stack) {
			out = stack[:total]
		} else {
			out = make([]byte, total)
		}
		copy(out, digits)
		for i := len(digits); i < total; i++ {
			out[i] = '0'
		}
		return wtf8.String(out)
	}
	point := len(digits) + digitExp
	if point <= 0 {
		zeros := -point
		total := 2 + zeros + len(digits)
		var stack [128]byte
		var out []byte
		if total <= len(stack) {
			out = stack[:total]
		} else {
			out = make([]byte, total)
		}
		out[0] = '0'
		out[1] = '.'
		for i := 2; i < 2+zeros; i++ {
			out[i] = '0'
		}
		copy(out[2+zeros:], digits)
		return wtf8.String(out)
	}
	total := len(digits) + 1
	var stack [128]byte
	out := stack[:total]
	copy(out, digits[:point])
	out[point] = '.'
	copy(out[point+1:], digits[point:])
	return wtf8.String(out)
}

// formatSmallRadix formats a positive non-integer float64 in a non-power-of-two radix using
// uint64 arithmetic. It reports false for a value outside [2^-8, 2^52) and when the digits
// cannot be produced exactly this way.
func formatSmallRadix(n float64, radix int) (wtf8.String, bool) {
	b := math.Float64bits(n)
	expBits := int((b >> 52) & 0x7ff)
	if expBits == 0 {
		return "", false
	}
	exp := expBits - 1075
	if exp < -60 || exp >= 0 {
		return "", false
	}
	mant := b & (1<<52 - 1)
	sig := (uint64(1) << 52) | mant
	even := sig&1 == 0
	shift := uint(-exp + 2)
	one := uint64(1) << shift
	mask := one - 1
	m := sig << 2
	deltaHi := uint64(2)
	deltaLo := uint64(2)
	if mant == 0 && expBits > 1 {
		deltaLo = 1
	}

	intPart := m >> shift
	frac := m & mask
	r := uint64(radix)
	oddRadix := radix&1 != 0
	belowOdd := intPart&1 != 0
	hasNonZero := intPart != 0

	var fracBuf [96]byte
	nf := 0
	for {
		if deltaHi > math.MaxUint64/r || nf >= len(fracBuf) {
			return "", false
		}
		deltaLo *= r
		deltaHi *= r
		hi, lo := bits.Mul64(frac, r)
		digit := (hi << (64 - shift)) | (lo >> shift)
		frac = lo & mask
		belowOdd = (belowOdd && oddRadix) != (digit&1 != 0)

		var loOK, hiOK bool
		if even {
			loOK = frac <= deltaLo
			hiOK = one-frac <= deltaHi
		} else {
			loOK = frac < deltaLo
			hiOK = one-frac < deltaHi
		}
		if !hasNonZero && digit == 0 {
			loOK = false
		}
		if loOK || hiOK {
			var roundUp bool
			if loOK && hiOK {
				half := one >> 1
				if frac > half || (frac == half && belowOdd) {
					roundUp = true
				}
			} else if hiOK {
				roundUp = true
			}
			if roundUp {
				digit++
			}
			if digit == r {
				carry := uint64(1)
				for k := nf - 1; k >= 0 && carry > 0; k-- {
					d := uint64(fracBuf[k]) + carry
					if d == r {
						fracBuf[k] = 0
					} else {
						fracBuf[k] = byte(d)
						carry = 0
					}
				}
				if carry > 0 {
					intPart++
				}
			} else {
				fracBuf[nf] = byte(digit)
				nf++
			}
			for nf > 0 && fracBuf[nf-1] == 0 {
				nf--
			}
			break
		}
		hasNonZero = hasNonZero || digit != 0
		fracBuf[nf] = byte(digit)
		nf++
	}

	var intBuf [64]byte
	ip := len(intBuf)
	if intPart == 0 {
		ip--
		intBuf[ip] = '0'
	} else {
		for intPart > 0 {
			ip--
			intBuf[ip] = radixDigits[intPart%r]
			intPart /= r
		}
	}
	intLen := len(intBuf) - ip
	if nf == 0 {
		return wtf8.String(intBuf[ip:]), true
	}
	var out [160]byte
	copy(out[:], intBuf[ip:])
	out[intLen] = '.'
	for i := range nf {
		out[intLen+1+i] = radixDigits[fracBuf[i]]
	}
	return wtf8.String(out[:intLen+1+nf]), true
}

// shortestRadixDigits returns the digits and exponent of the closest shortest radix representation of n.
func shortestRadixDigits(n float64, radix int) (string, int) {
	// Start with a grid coarser than the entire rounding interval, including
	// at subnormal values. Each finer grid contains all the preceding points.
	ulpExponent := max(math.Ilogb(n)-52, -1074)
	exponent := int(math.Floor(float64(ulpExponent)/math.Log2(float64(radix)))) + 2
	base := big.NewRat(int64(radix), 1)
	var quantum big.Rat
	if exponent >= 0 {
		quantum.SetInt(new(big.Int).Exp(base.Num(), big.NewInt(int64(exponent)), nil))
	} else {
		quantum.SetFrac(big.NewInt(1), new(big.Int).Exp(base.Num(), big.NewInt(int64(-exponent)), nil))
	}
	var scaled big.Rat
	scaled.Quo(scaled.SetFloat64(n), &quantum)
	one := big.NewInt(1)
	var below, above, remainder big.Int
	var candidate big.Rat
	for {
		below.QuoRem(scaled.Num(), scaled.Denom(), &remainder)
		// A subnormal can round from one digit on either side of a radix
		// power. Compare both at the position of its first nonzero digit.
		if below.Sign() > 0 {
			above.Add(&below, one)
			near, far := &below, &above
			half := remainder.Lsh(&remainder, 1).Cmp(scaled.Denom())
			if half > 0 || half == 0 && below.Bit(0) != 0 {
				near, far = far, near
			}
			// At a power of two the rounding interval can be asymmetric.
			for _, significand := range [...]*big.Int{near, far} {
				candidate.Mul(candidate.SetInt(significand), &quantum)
				if rounded, _ := candidate.Float64(); rounded == n {
					digits := significand.Text(radix)
					significant := strings.TrimRight(digits, "0")
					return significant, exponent + len(digits) - len(significant)
				}
			}
		}
		exponent--
		quantum.Quo(&quantum, base)
		scaled.Mul(&scaled, base)
	}
}

// ToInt32 implements ToInt32 for a number.
func ToInt32(f float64) int32 {
	if InInt64Range(f) {
		return int32(int64(f))
	}
	return int32(toUint32Slow(f))
}

// ToUint32 implements ToUint32 for a number.
func ToUint32(f float64) uint32 {
	if InInt64Range(f) {
		return uint32(int64(f))
	}
	return toUint32Slow(f)
}

// InInt64Range reports whether f is in the symmetric open range (-2**63, 2**63), excluding
// -2**63. When true, int64(f) is f rounded toward zero, ToInt32(f) is int32(int64(f)), and
// ToUint32(f) is uint32(int64(f)).
func InInt64Range(f float64) bool {
	return math.Abs(f) < 1<<63
}

// TruncInt64 converts f toward zero to an int64 when f is in (-2**63, 2**63), excluding -2**63.
// On arm64, raw int64(f) saturates values >= 2**63 to math.MaxInt64, which converts back
// to 2**63; callers should use TruncInt64 or ExactInt64 instead of raw int64(f).
func TruncInt64(f float64) (int64, bool) {
	if !InInt64Range(f) {
		return 0, false
	}
	return int64(f), true
}

// ExactInt64 converts f to an int64 when f is an integer in the int64 range [-2**63, 2**63).
func ExactInt64(f float64) (int64, bool) {
	if !InInt64Range(f) {
		if f == -1<<63 {
			return -1 << 63, true
		}
		return 0, false
	}
	i := int64(f)
	return i, float64(i) == f
}

func toUint32Slow(f float64) uint32 {
	if f != f || math.IsInf(f, 0) {
		return 0
	}
	// The remainder is exact, and fits in an int64 with either sign.
	return uint32(int64(math.Mod(math.Trunc(f), 4294967296)))
}

// ToUint8Clamp implements ToUint8Clamp for a number.
func ToUint8Clamp(f float64) byte {
	if f >= 0 && f <= 255 {
		if i := byte(f); float64(i) == f {
			return i
		}
		return byte(math.RoundToEven(f))
	}
	if f > 255 {
		return 255
	}
	// Negative numbers and NaN.
	return 0
}

// ToIntegerOrInfinity implements ToIntegerOrInfinity for a number.
func ToIntegerOrInfinity(f float64) float64 {
	if f != f {
		return 0
	}
	// Adding zero turns -0 into +0.
	return math.Trunc(f) + 0
}

// RelativeIndex resolves an index argument that counts from the end when negative
// against a length, clamping the result to the range from 0 to length.
func RelativeIndex(f float64, length int) int {
	f = ToIntegerOrInfinity(f)
	if f < 0 {
		f += float64(length)
		if f < 0 {
			return 0
		}
		return int(f)
	}
	if f > float64(length) {
		return length
	}
	return int(f)
}

// ClampRelativeIndex resolves an integer or infinite relative index against a length.
func ClampRelativeIndex(f float64, length int64) int64 {
	if f < 0 {
		return int64(math.Max(f+float64(length), 0))
	}
	return int64(math.Min(f, float64(length)))
}

// ToLength implements ToLength for a number.
func ToLength(f float64) int64 {
	f = ToIntegerOrInfinity(f)
	if f <= 0 {
		return 0
	}
	if f >= MaxSafeInteger {
		return MaxSafeInteger
	}
	return int64(f)
}

// Errors of StringToBigInt.
var (
	// ErrNotBigInt is the error of a string that is not a BigInt literal.
	ErrNotBigInt = errors.New("numconv: not a BigInt literal")
	// ErrBigIntTooLarge is the error of a BigInt literal with too many bits.
	ErrBigIntTooLarge = errors.New("numconv: BigInt too large")
)

// ParseSmallBigInt parses a decimal BigInt string of at most 18 digits (with optional ASCII
// whitespace and sign) directly into an int64 without heap allocation. It reports false for
// strings that need the general [StringToBigInt] path.
func ParseSmallBigInt(str wtf8.String) (int64, bool) {
	if len(str) > poll.Interval {
		return 0, false
	}
	i, j := 0, len(str)
	for i < j && (str[i] == ' ' || str[i] == '\t' || str[i] == '\n' || str[i] == '\r') {
		i++
	}
	for j > i && (str[j-1] == ' ' || str[j-1] == '\t' || str[j-1] == '\n' || str[j-1] == '\r') {
		j--
	}
	if i == j {
		return 0, true
	}
	neg := false
	switch str[i] {
	case '-':
		neg = true
		i++
	case '+':
		i++
	}
	if i == j || j-i > 18 {
		return 0, false
	}
	var u uint64
	for k := i; k < j; k++ {
		c := str[k]
		if c < '0' || c > '9' {
			return 0, false
		}
		u = u*10 + uint64(c-'0')
	}
	if neg {
		return -int64(u), true
	}
	return int64(u), true
}

func bigIntDigits(poller poll.Poller, str wtf8.String) (digits string, radix int, neg bool) {
	s := string(trimWhiteSpace(poller, str, true, true))
	if s == "" {
		return "0", 10, false
	}
	radix = 10
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			radix = 16
		case 'o', 'O':
			radix = 8
		case 'b', 'B':
			radix = 2
		}
		if radix != 10 {
			s = s[2:]
		}
	}

	if radix == 10 && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "" {
		return "", 10, false
	}
	s = s[skipZeros(poller, s, 0):]
	if s == "" {
		return "0", 10, false
	}
	return s, radix, neg
}

// CompareBigIntString compares x with the integer denoted by str and reports whether str is valid.
func CompareBigIntString(poller poll.Poller, x *big.Int, str wtf8.String, maxBits int) (int, bool) {
	y, err := StringToBigInt(poller, str, maxBits)
	if err == nil {
		return x.Cmp(y), true
	}
	if errors.Is(err, ErrNotBigInt) {
		return 0, false
	}
	if x.BitLen() <= maxBits || x.Sign() != y.Sign() {
		return -y.Sign(), true
	}
	// A literal or a value created before lowering the limit can itself be too
	// large. Compare its digits without constructing another oversized integer.
	s, radix, _ := bigIntDigits(poller, str)
	d := FormatBigInt(poller, x, radix)
	if x.Sign() < 0 {
		d = d[1:]
	}
	if len(d) != len(s) {
		return x.Sign() * cmp.Compare(len(d), len(s)), true
	}
	for i := range len(d) {
		if i&0xffff == 0 && poller != nil {
			poller.Poll()
		}
		if c := cmp.Compare(DigitValue(d[i]), DigitValue(s[i])); c != 0 {
			return x.Sign() * c, true
		}
	}
	return 0, true
}

// StringToBigInt implements StringToBigInt. It returns [ErrNotBigInt] when str is not a BigInt
// literal, and -1 or 1, the sign of the value, with [ErrBigIntTooLarge] when the value has more
// than maxBits bits. poller, which may be nil, is called between the steps of a long conversion
// and may stop it by panicking.
func StringToBigInt(poller poll.Poller, str wtf8.String, maxBits int) (*big.Int, error) {
	s, radix, neg := bigIntDigits(poller, str)
	if s == "" {
		return nil, ErrNotBigInt
	}
	// A value of n digits has more than (n-1) log2(radix) bits.
	if float64(len(s)-1)*math.Log2(float64(radix)) > float64(maxBits) {
		if !validDigits(poller, s, radix) {
			return nil, ErrNotBigInt
		}
		if neg {
			return big.NewInt(-1), ErrBigIntTooLarge
		}
		return big.NewInt(1), ErrBigIntTooLarge
	}
	i, ok := ParseBigInt(poller, s, radix)
	if !ok {
		return nil, ErrNotBigInt
	}
	if neg {
		i.Neg(i)
	}
	if i.BitLen() > maxBits {
		return big.NewInt(int64(i.Sign())), ErrBigIntTooLarge
	}
	return i, nil
}

// ParseFloat implements parseFloat: the longest prefix of str that is a decimal literal. poller is
// as for [StringToNumber].
func ParseFloat(poller poll.Poller, str wtf8.String) float64 {
	s := string(trimWhiteSpace(poller, str, true, false))
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if strings.HasPrefix(s[i:], "Infinity") {
		if s[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	start := i
	i = skipRadixDigits(poller, s, i, 10)
	digits := i - start
	if i < len(s) && s[i] == '.' {
		j := skipRadixDigits(poller, s, i+1, 10)
		digits += j - i - 1
		if digits > 0 {
			i = j
		}
	}
	if digits == 0 {
		return math.NaN()
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if k := skipRadixDigits(poller, s, j, 10); k > j {
			i = k
		}
	}
	return ParseValidatedDecimal(poller, s[:i])
}

// ParseValidatedDecimal returns the value of s, a validated StrDecimalLiteral other than
// Infinity, rounded to the nearest number. It tries the fast exact conversion before falling
// back to [ParseDecimal]. poller is as for [StringToNumber].
func ParseValidatedDecimal(poller poll.Poller, s string) float64 {
	if f, ok := parseClingerFast(wtf8.String(s)); ok {
		return f
	}
	return ParseDecimal(poller, s)
}

// ParseInt implements parseInt. poller is as for [StringToNumber].
func ParseInt(poller poll.Poller, str wtf8.String, radix int) float64 {
	s := string(trimWhiteSpace(poller, str, true, false))
	neg := false
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	strip := true
	if radix != 0 {
		if radix < 2 || radix > 36 {
			return math.NaN()
		}
		strip = radix == 16
	} else {
		radix = 10
	}
	if strip && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
		radix = 16
	}
	end := skipRadixDigits(poller, s, 0, radix)
	if end == 0 {
		return math.NaN()
	}
	var n float64
	if radix == 10 {
		// The decimal parser rounds correctly for any number of digits.
		n = ParseValidatedDecimal(poller, s[:end])
	} else {
		n, _ = ParseRadixDigits(poller, s[:end], radix)
	}
	if neg {
		return -n
	}
	return n
}
