// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package number implements the locale-independent and locale-dependent number formatting of
// ECMA-402: the Intl mathematical values, their rounding, and the parts that Intl.NumberFormat
// formats them into.
package number

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// Decimal is an Intl mathematical value: a decimal number, negative zero, an infinity or
// not-a-number.
type Decimal struct {
	nan bool
	inf bool
	neg bool
	// digits are the decimal digits of the coefficient without leading or trailing zeros. They
	// are empty for zero.
	digits     string
	backingLen int
	// exp is the power of ten that the coefficient is multiplied by.
	exp int
}

// nan returns not-a-number.
func nan() Decimal {
	return Decimal{
		nan: true,
	}
}

// inf returns positive infinity, or negative infinity when neg is true.
func inf(neg bool) Decimal {
	return Decimal{
		inf: true,
		neg: neg,
	}
}

// IsNaN reports whether d is not-a-number.
func (d Decimal) IsNaN() bool {
	return d.nan
}

// IsInf reports whether d is an infinity.
func (d Decimal) IsInf() bool {
	return d.inf
}

// isZero reports whether d is zero or negative zero.
func (d Decimal) isZero() bool {
	return !d.nan && !d.inf && d.digits == ""
}

// newDecimal returns the value of the digits in text, which may have leading and trailing zeros,
// times ten to the power of exp.
func newDecimal(poller poll.Poller, neg bool, text wtf8.BackedString, exp int) Decimal {
	s := trimLeftZeros(poller, text.Str)
	n := len(s)
	s = trimRightZeros(poller, s)
	exp += n - len(s)
	if s == "" {
		exp = 0
	}
	digits := wtf8.NewBackedString(poller, s, text.Backing)
	return Decimal{
		neg:        neg,
		digits:     digits.Str,
		backingLen: digits.Backing,
		exp:        exp,
	}
}

// FromFloat returns the Intl mathematical value of the Number f.
func FromFloat(f float64) Decimal {
	switch {
	case math.IsNaN(f):
		return nan()
	case math.IsInf(f, 0):
		return inf(f < 0)
	case f == 0:
		return Decimal{
			neg: math.Signbit(f),
		}
	}
	s := strconv.FormatFloat(math.Abs(f), 'e', -1, 64)
	mant, e, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(e)
	whole, frac, _ := strings.Cut(mant, ".")
	return newDecimal(nil, f < 0, wtf8.NewBackedString(nil, whole+frac, len(s)), exp-len(frac))
}

// FromInteger returns the decimal value of the base-10 integer string s, which may start
// with a minus sign, calling poller periodically for long inputs.
func FromInteger(poller poll.Poller, s string) Decimal {
	neg := strings.HasPrefix(s, "-")
	return newDecimal(poller, neg, wtf8.NewBackedString(poller, strings.TrimPrefix(s, "-"), len(s)), 0)
}

// scanStep is the number of bytes scanned between two calls of a poll function.
const scanStep = 1 << 16

func callPoll(poller poll.Poller) {
	if poller != nil {
		poller.Poll()
	}
}

func skipDecimalDigits(poller poll.Poller, s string, i int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && '0' <= s[i] && s[i] <= '9' {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		callPoll(poller)
	}
}

func skipRadixDigits(poller poll.Poller, s string, i, radix int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && numconv.DigitValue(s[i]) < radix {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		callPoll(poller)
	}
}

func trimLeftZeros(poller poll.Poller, s string) string {
	i := 0
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && s[i] == '0' {
			i++
		}
		if i < end || i == len(s) {
			return s[i:]
		}
		callPoll(poller)
	}
}

func trimRightZeros(poller poll.Poller, s string) string {
	i := len(s)
	for {
		start := max(0, i-scanStep)
		for i > start && s[i-1] == '0' {
			i--
		}
		if i > start || i == 0 {
			return s[:i]
		}
		callPoll(poller)
	}
}

func trimWhiteSpace(poller poll.Poller, s wtf8.String, start, end bool) wtf8.String {
	return xstrings.TrimWhiteSpace(poller, s, start, end)
}

// Parse returns the Intl mathematical value of the String s as ToIntlMathematicalValue
// converts it: the exact value of a StringNumericLiteral, not-a-number for any other string,
// and an infinity or zero for a value that rounds to one as a Number. poller, which may be nil,
// is called now and then during a long string, and may stop it by panicking.
func Parse(poller poll.Poller, s string) Decimal {
	return ParseBacked(poller, s, len(s))
}

// ParseBacked is Parse for a string backed by a buffer of backingLen bytes.
func ParseBacked(poller poll.Poller, s string, backingLen int) Decimal {
	t := string(trimWhiteSpace(poller, wtf8.String(s), true, true))
	if t == "" {
		return Decimal{}
	}
	if len(t) > 2 && t[0] == '0' {
		radix := 0
		switch t[1] {
		case 'x', 'X':
			radix = 16
		case 'o', 'O':
			radix = 8
		case 'b', 'B':
			radix = 2
		}
		if radix != 0 {
			if skipRadixDigits(poller, t, 2, radix) != len(t) {
				return nan()
			}
			// A value of more bits than this is beyond the largest finite Number.
			const maxBits = 1100
			digits := trimLeftZeros(poller, t[2:])
			if len(digits)-1 > maxBits/bits.Len(uint(radix-1)) {
				return inf(false)
			}
			i, ok := new(big.Int).SetString("0"+digits, radix)
			if !ok {
				return nan()
			}
			return roundedToNumber(poller, FromInteger(poller, i.String()), s)
		}
	}
	neg := false
	u := t
	switch u[0] {
	case '+':
		u = u[1:]
	case '-':
		neg = true
		u = u[1:]
	}
	if u == "Infinity" {
		return inf(neg)
	}
	d, ok := parseDecimal(poller, u)
	if !ok {
		return nan()
	}
	digits := wtf8.NewBackedString(poller, d.digits, max(len(s), backingLen))
	d.digits, d.backingLen = digits.Str, digits.Backing
	d.neg = neg
	return roundedToNumber(poller, d, s)
}

// parseExponent parses an unsigned ASCII digit sequence s with sign neg into an int64
// exponent, clamping magnitudes above 10^16.
func parseExponent(poller poll.Poller, s string, neg bool) int64 {
	const (
		maxExpDigits = 16
		maxExp       = int64(1e16)
	)
	e := trimLeftZeros(poller, s)
	var exp int64
	if len(e) > maxExpDigits {
		exp = maxExp
	} else {
		for i := 0; i < len(e); i++ {
			exp = exp*10 + int64(e[i]-'0')
		}
	}
	if neg {
		return -exp
	}
	return exp
}

// decimalFromAdjusted returns the Decimal for non-empty normalized digits with exponent
// exp+adj, returning inf or zero when the magnitude is outside the range of finite Numbers.
func decimalFromAdjusted(digits string, exp, adj int64) Decimal {
	finalExp := exp + adj
	mag := int64(len(digits)-1) + finalExp
	if mag > 400 {
		return inf(false)
	}
	if mag < -400 {
		return Decimal{}
	}
	return Decimal{
		digits: digits,
		exp:    int(finalExp),
	}
}

// parseDecimal parses s as StrUnsignedDecimalLiteral other than Infinity.
func parseDecimal(poller poll.Poller, s string) (Decimal, bool) {
	i := skipDecimalDigits(poller, s, 0)
	whole := s[:i]
	var frac string
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		i = skipDecimalDigits(poller, s, i)
		frac = s[start:i]
	}
	if whole == "" && frac == "" {
		return Decimal{}, false
	}
	var exp int64
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		expNeg := false
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			expNeg = s[i] == '-'
			i++
		}
		start := i
		i = skipDecimalDigits(poller, s, i)
		if i == start {
			return Decimal{}, false
		}
		exp = parseExponent(poller, s[start:i], expNeg)
	}
	if i != len(s) {
		return Decimal{}, false
	}
	w := trimLeftZeros(poller, whole)
	if w == "" {
		f := trimLeftZeros(poller, frac)
		if f == "" {
			return Decimal{}, true
		}
		digits := trimRightZeros(poller, f)
		adj := int64(len(f)-len(digits)) - int64(len(frac))
		return decimalFromAdjusted(digits, exp, adj), true
	}
	f := trimRightZeros(poller, frac)
	if f == "" {
		digits := trimRightZeros(poller, w)
		adj := int64(len(w) - len(digits))
		return decimalFromAdjusted(digits, exp, adj), true
	}
	// Check the magnitude before concatenating w and f so out-of-range inputs avoid allocating.
	mag := int64(len(w)-1) + exp
	if mag > 400 {
		return inf(false), true
	}
	if mag < -400 {
		return Decimal{}, true
	}
	if n := len(w) + len(f); n > poll.Chunk {
		if poller != nil {
			poller.Poll()
		}
		var b strings.Builder
		b.Grow(min(n, scanStep))
		writeStringChunked(poller, &b, w)
		writeStringChunked(poller, &b, f)
		return decimalFromAdjusted(b.String(), exp, -int64(len(f))), true
	}
	return decimalFromAdjusted(w+f, exp, -int64(len(f))), true
}

// roundedToNumber returns d, or the infinity or zero that d rounds to as a Number. s is the
// string that d was parsed from.
func roundedToNumber(poller poll.Poller, d Decimal, s string) Decimal {
	if d.digits == "" {
		return d
	}
	// The magnitude decides the cases far from the range of Numbers without parsing s.
	switch mag := d.magnitude(); {
	case mag > 400:
		return inf(d.neg)
	case mag < -400:
		return Decimal{
			neg: d.neg,
		}
	}
	f := numconv.StringToNumber(poller, wtf8.String(s))
	switch {
	case math.IsInf(f, 0):
		return inf(d.neg)
	case f == 0:
		return Decimal{
			neg: d.neg,
		}
	}
	return d
}

// magnitude returns the power of ten of the most significant digit of d, which is finite
// and not zero.
func (d Decimal) magnitude() int {
	return len(d.digits) - 1 + d.exp
}

// abs returns the absolute value of d.
func (d Decimal) abs() Decimal {
	d.neg = false
	return d
}

// scale returns d times ten to the power of n, for d that is finite.
func (d Decimal) scale(n int) Decimal {
	if d.digits != "" {
		d.exp += n
	}
	return d
}

// String returns d as a decimal string without an exponent, for d that is finite.
func (d Decimal) String() string {
	var b strings.Builder
	if d.neg {
		b.WriteByte('-')
	}
	b.WriteString(d.plain())
	return b.String()
}

// plain returns the absolute value of the finite d as a decimal string without an exponent.
func (d Decimal) plain() string {
	if d.digits == "" {
		return "0"
	}
	if d.exp >= 0 {
		return d.digits + strings.Repeat("0", d.exp)
	}
	n := len(d.digits) + d.exp
	if n > 0 {
		return d.digits[:n] + "." + d.digits[n:]
	}
	return "0." + strings.Repeat("0", -n) + d.digits
}

// unsignedRoundingMode is an unsigned rounding mode of ECMA-402.
type unsignedRoundingMode int

const (
	roundZero unsignedRoundingMode = iota
	roundInfinity
	roundHalfZero
	roundHalfInfinity
	roundHalfEven
)

// unsignedRoundingModeOf implements GetUnsignedRoundingMode.
func unsignedRoundingModeOf(mode string, neg bool) unsignedRoundingMode {
	switch mode {
	case "ceil":
		if neg {
			return roundZero
		}
		return roundInfinity
	case "floor":
		if neg {
			return roundInfinity
		}
		return roundZero
	case "expand":
		return roundInfinity
	case "trunc":
		return roundZero
	case "halfCeil":
		if neg {
			return roundHalfZero
		}
		return roundHalfInfinity
	case "halfFloor":
		if neg {
			return roundHalfInfinity
		}
		return roundHalfZero
	case "halfTrunc":
		return roundHalfZero
	case "halfEven":
		return roundHalfEven
	}
	return roundHalfInfinity
}

func concatZeros(poller poll.Poller, prefix string, zeros int) string {
	if zeros <= 0 {
		return prefix
	}
	if poller == nil || len(prefix)+zeros <= scanStep {
		return prefix + strings.Repeat("0", zeros)
	}
	const zeroChunk = "0000000000000000000000000000000000000000000000000000000000000000"
	var b strings.Builder
	b.Grow(min(len(prefix)+zeros, scanStep))
	for i, end := range poll.Ranges(poller, len(prefix), scanStep) {
		b.WriteString(prefix[i:end])
	}
	var written int
	for zeros > 0 {
		if written >= scanStep {
			written = 0
			poller.Poll()
		}
		k := min(zeros, len(zeroChunk))
		b.WriteString(zeroChunk[:k])
		zeros -= k
		written += k
	}
	return b.String()
}

func writeStringChunked(poller poll.Poller, b *strings.Builder, s string) {
	for i, end := range poll.Ranges(poller, len(s), scanStep) {
		b.WriteString(s[i:end])
	}
}

func concatWithDot(poller poll.Poller, a, b string) string {
	if poller == nil || len(a)+1+len(b) <= scanStep {
		return a + "." + b
	}
	var sb strings.Builder
	sb.Grow(min(len(a)+1+len(b), scanStep))
	writeStringChunked(poller, &sb, a)
	sb.WriteByte('.')
	writeStringChunked(poller, &sb, b)
	return sb.String()
}

func concatLeadingZeros(poller poll.Poller, prefix string, zeros int, suffix string) string {
	if zeros <= 0 {
		if prefix == "" {
			return suffix
		}
		if poller == nil || len(prefix)+len(suffix) <= scanStep {
			return prefix + suffix
		}
		var sb strings.Builder
		sb.Grow(min(len(prefix)+len(suffix), scanStep))
		writeStringChunked(poller, &sb, prefix)
		writeStringChunked(poller, &sb, suffix)
		return sb.String()
	}
	if poller == nil || len(prefix)+zeros+len(suffix) <= scanStep {
		return prefix + strings.Repeat("0", zeros) + suffix
	}
	const zeroChunk = "0000000000000000000000000000000000000000000000000000000000000000"
	var sb strings.Builder
	sb.Grow(min(len(prefix)+zeros+len(suffix), scanStep))
	writeStringChunked(poller, &sb, prefix)
	var written int
	for zeros > 0 {
		if written >= scanStep {
			written = 0
			poller.Poll()
		}
		k := min(zeros, len(zeroChunk))
		sb.WriteString(zeroChunk[:k])
		zeros -= k
		written += k
	}
	writeStringChunked(poller, &sb, suffix)
	return sb.String()
}

// roundTo returns the non-negative finite x rounded to a multiple of inc times ten to the
// power of mag with the mode m, as the decimal digits of the coefficient of that multiple
// without leading zeros. inc is from 1 to 5000.
func roundTo(poller poll.Poller, x Decimal, mag int, inc int64, m unsignedRoundingMode) wtf8.BackedString {
	if x.digits == "" {
		return wtf8.NewBackedString(poller, "0", 1)
	}
	// x / 10^mag = n + f with the digits n of an integer and the digits f of a fraction below 1
	// without trailing zeros. lead is the number of the zeros between the point and f.
	var n, f string
	var lead int
	switch e := x.exp - mag; {
	case e >= 0:
		n = concatZeros(poller, x.digits, e)
	case len(x.digits)+e > 0:
		k := len(x.digits) + e
		n, f = x.digits[:k], x.digits[k:]
	default:
		n, f = "0", x.digits
		lead = -(len(x.digits) + e)
	}
	q, rem := divSmall(poller, n, inc)
	backing := max(x.backingLen, len(x.digits))
	if inc != 1 || x.exp > mag {
		// Division and zero padding produce independent digits.
		backing = len(q)
	}
	if rem == 0 && f == "" {
		return wtf8.NewBackedString(poller, q, backing)
	}
	up := false
	switch m {
	case roundZero:
	case roundInfinity:
		up = true
	default:
		// c is the sign of 2 × (rem + f) - inc, where f is below 1.
		var c int
		switch k := inc - 2*rem; {
		case f == "":
			c = -cmpInt(k, 0)
		case k <= 0:
			c = 1
		case k >= 2:
			c = -1
		case lead > 0 || f < "5":
			c = -1
		case f == "5":
			c = 0
		default:
			c = 1
		}
		switch {
		case c > 0:
			up = true
		case c == 0:
			switch m {
			case roundHalfInfinity:
				up = true
			case roundHalfEven:
				up = (q[len(q)-1]-'0')%2 == 1
			}
		}
	}
	if up {
		q = addOne(poller, q)
		backing = len(q)
	}
	return wtf8.NewBackedString(poller, q, backing)
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// divSmall returns the quotient and the remainder of the non-negative integer of the decimal
// digits n divided by d, which is from 1 to 5000. The quotient has no leading zeros.
func divSmall(poller poll.Poller, n string, d int64) (string, int64) {
	if d == 1 {
		return n, 0
	}
	q := make([]byte, 0, len(n))
	var r int64
	for i := 0; i < len(n); i++ {
		if poller != nil && i&(scanStep-1) == scanStep-1 {
			poller.Poll()
		}
		r = r*10 + int64(n[i]-'0')
		if len(q) > 0 || r >= d {
			q = append(q, byte('0'+r/d))
		}
		r %= d
	}
	if len(q) == 0 {
		return "0", r
	}
	return string(q), r
}

// mulSmall returns the decimal digits of the non-negative integer of the decimal digits n
// without leading zeros times m, which is from 1 to 5000.
func mulSmall(poller poll.Poller, n string, m int64) string {
	if m == 1 || n == "0" {
		return n
	}
	out := make([]byte, len(n)+4)
	var carry int64
	for i := len(n) - 1; i >= 0; i-- {
		if poller != nil && (len(n)-1-i)&(scanStep-1) == scanStep-1 {
			poller.Poll()
		}
		p := int64(n[i]-'0')*m + carry
		out[i+4] = byte('0' + p%10)
		carry = p / 10
	}
	i := 4
	for carry > 0 {
		i--
		out[i] = byte('0' + carry%10)
		carry /= 10
	}
	return string(out[i:])
}

// addOne returns the decimal digits of the non-negative integer of the decimal digits n plus
// one.
func addOne(poller poll.Poller, n string) string {
	b := []byte(n)
	for i := len(b) - 1; i >= 0; i-- {
		if poller != nil && (len(b)-1-i)&(scanStep-1) == scanStep-1 {
			poller.Poll()
		}
		if b[i] != '9' {
			b[i]++
			return string(b)
		}
		b[i] = '0'
	}
	return "1" + string(b)
}

// rawResult is the result of ToRawPrecision or ToRawFixed.
type rawResult struct {
	formattedString   wtf8.BackedString
	roundedNumber     Decimal
	integerDigits     int
	roundingMagnitude int
}

// toRawPrecision implements ToRawPrecision for the non-negative finite x.
func toRawPrecision(poller poll.Poller, x Decimal, minP, maxP int, m unsignedRoundingMode) rawResult {
	p := maxP
	var coefficient wtf8.BackedString
	var e int
	var final Decimal
	if x.digits == "" {
		coefficient = wtf8.NewBackedString(poller, strings.Repeat("0", p), p)
	} else {
		e = x.magnitude()
		coefficient = roundTo(poller, x, e-p+1, 1, m)
		if len(coefficient.Str) > p {
			// The value rounded up to the next power of ten.
			e++
			coefficient = wtf8.NewBackedString(poller, coefficient.Str[:p], coefficient.Backing)
		}
		final = newDecimal(poller, false, coefficient, e-p+1)
	}
	digits := coefficient.Str
	var s string
	var intDigits int
	switch {
	case e >= p-1:
		s = concatZeros(poller, digits, e-p+1)
		intDigits = e + 1
	case e >= 0:
		s = concatWithDot(poller, digits[:e+1], digits[e+1:])
		intDigits = e + 1
	default:
		s = concatLeadingZeros(poller, "0.", -(e + 1), digits)
		intDigits = 1
	}
	if e < p-1 && maxP > minP {
		cut := maxP - minP
		for cut > 0 && s[len(s)-1] == '0' {
			s = s[:len(s)-1]
			cut--
		}
		s = strings.TrimSuffix(s, ".")
	}
	return rawResult{
		formattedString:   wtf8.NewBackedString(poller, s, coefficient.Backing),
		roundedNumber:     final,
		integerDigits:     intDigits,
		roundingMagnitude: e - p + 1,
	}
}

// toRawFixed implements ToRawFixed for the non-negative finite x.
func toRawFixed(poller poll.Poller, x Decimal, minF, maxF, inc int, m unsignedRoundingMode) rawResult {
	f := maxF
	coefficient := roundTo(poller, x, -f, int64(inc), m)
	if inc != 1 {
		coefficient = wtf8.NewBackedString(poller, mulSmall(poller, coefficient.Str, int64(inc)), 0)
	}
	final := newDecimal(poller, false, coefficient, -f)
	s := coefficient.Str
	var intDigits int
	if f != 0 {
		k := len(s)
		if k <= f {
			s = concatLeadingZeros(poller, "", f+1-k, s)
			k = f + 1
		}
		a, b := s[:k-f], s[k-f:]
		s = concatWithDot(poller, a, b)
		intDigits = len(a)
	} else {
		intDigits = len(s)
	}
	cut := maxF - minF
	for cut > 0 && s[len(s)-1] == '0' {
		s = s[:len(s)-1]
		cut--
	}
	s = strings.TrimSuffix(s, ".")
	return rawResult{
		formattedString:   wtf8.NewBackedString(poller, s, coefficient.Backing),
		roundedNumber:     final,
		integerDigits:     intDigits,
		roundingMagnitude: -f,
	}
}
