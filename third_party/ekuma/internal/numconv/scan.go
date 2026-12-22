// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv

import (
	"math"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// scanStep is the number of bytes that a conversion of a long string scans between two calls of
// its poll function.
const scanStep = 1 << 16

// callPoll calls poller unless it is nil.
func callPoll(poller poll.Poller) {
	if poller != nil {
		poller.Poll()
	}
}

// skipRadixDigits returns the end of the run of digits of the radix in s from i, calling poller
// between the steps of a long run.
func skipRadixDigits(poller poll.Poller, s string, i, radix int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && DigitValue(s[i]) < radix {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		callPoll(poller)
	}
}

// skipZeros returns the end of the run of zeros in s from i, calling poller between the steps of a
// long run.
func skipZeros(poller poll.Poller, s string, i int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && s[i] == '0' {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		callPoll(poller)
	}
}

// trimWhiteSpace is [xstrings.TrimWhiteSpace], calling poller over long runs of white space.
func trimWhiteSpace(poller poll.Poller, s wtf8.String, start, end bool) wtf8.String {
	return xstrings.TrimWhiteSpace(poller, s, start, end)
}

// maxDecimalDigits is the number of significant digits that ParseDecimal keeps. Together with a
// sticky digit for the rest, they decide the rounding of any value to a number, and they stay
// below the length from which strconv.ParseFloat misplaces the decimal point before Go 1.28
// (go.dev/issue/82118).
const maxDecimalDigits = 780

// ParseDecimal returns the value of s, a StrDecimalLiteral other than Infinity, rounded to the
// nearest number. poller is as for [StringToNumber].
func ParseDecimal(poller poll.Poller, s string) float64 {
	if len(s) <= maxDecimalDigits {
		// ParseFloat rounds correctly and returns an infinity when the value is out of range.
		f, _ := strconv.ParseFloat(s, 64)
		return f
	}
	// The value is 0.d × 10^(point-first) × 10^exp for the digits d from the first
	// significant one, of which the first maxDecimalDigits are kept.
	b := make([]byte, 0, maxDecimalDigits+32)
	i := 0
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			b = append(b, '-')
		}
		i++
	}
	mantissa := len(b)
	var point int
	first := -1
	sticky := false
	// count is the number of digits read.
	count := 0
	// digits reads the run of digits from j and returns its end.
	digits := func(j int) int {
		if first < 0 {
			z := skipZeros(poller, s, j)
			count += z - j
			j = z
			if j < len(s) && s[j] >= '1' && s[j] <= '9' {
				first = count
			}
		}
		start := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' && len(b)-mantissa < maxDecimalDigits {
			b = append(b, s[j])
			j++
		}
		count += j - start
		end := skipRadixDigits(poller, s, j, 10)
		if !sticky && skipZeros(poller, s, j) < end {
			sticky = true
		}
		count += end - j
		return end
	}
	i = digits(i)
	point = count
	if i < len(s) && s[i] == '.' {
		i = digits(i + 1)
	}
	if first < 0 {
		// Every digit is zero.
		if mantissa > 0 {
			return math.Copysign(0, -1)
		}
		return 0
	}
	if sticky {
		b = append(b, '1')
	}
	var exp int64
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		neg := false
		if s[i] == '+' || s[i] == '-' {
			neg = s[i] == '-'
			i++
		}
		i = skipZeros(poller, s, i)
		// The mantissa can offset at most count decimal places. Beyond that,
		// 324 more places guarantee infinity or zero even if more digits follow.
		limit := int64(count) + 324
		for ; i < len(s) && exp < limit; i++ {
			exp = exp*10 + int64(s[i]-'0')
		}
		if neg {
			exp = -exp
		}
	}
	exp += int64(point-first) - int64(len(b)-mantissa)
	b = append(b, 'e')
	b = strconv.AppendInt(b, exp, 10)
	f, _ := strconv.ParseFloat(string(b), 64)
	return f
}
