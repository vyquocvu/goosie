// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package json implements JSON for JavaScript values, whose strings are in WTF-8: parsing text
// into values, calling a reviver on them, converting values to text, and the lexical grammar.
//
// A scanning function takes the text and the index at which to start. It returns the index
// after what it scanned and true, or the index of the first byte that does not fit the grammar
// and false. An index equal to the length of the text means that the text ended too early.
package json

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// isSpace reports whether c is JSON whitespace.
func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// skipSpace returns the index of the first byte at or after i that is not whitespace.
// poller is as for [scanNumber].
func skipSpace(poller poll.Poller, s wtf8.String, i int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && isSpace(s[i]) {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		if poller != nil {
			poller.Poll()
		}
	}
}

// scanLiteral scans the literal word, such as true, at i.
func scanLiteral(s wtf8.String, i int, word wtf8.String) (int, bool) {
	if strings.HasPrefix(string(s[i:]), string(word)) {
		return i + len(word), true
	}
	for k := 0; k < len(word) && i < len(s) && s[i] == word[k]; k++ {
		i++
	}
	return i, false
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// scanNumber scans a number at i and returns its value. poller, which may be nil, is called now and
// then while a long number is scanned, and may stop the scan by panicking.
func scanNumber(poller poll.Poller, s wtf8.String, i int) (float64, int, bool) {
	start := i
	neg := false
	if i < len(s) && s[i] == '-' {
		neg = true
		i++
	}
	if i >= len(s) || !isDigit(s[i]) {
		return 0, i, false
	}
	var n int64
	digits := 0
	if s[i] == '0' {
		i++
		digits = 1
	} else {
		for i < len(s) && isDigit(s[i]) && digits < 15 {
			n = n*10 + int64(s[i]-'0')
			i++
			digits++
		}
		if i < len(s) && isDigit(s[i]) {
			end := skipDigits(poller, s, i)
			digits += end - i
			i = end
		}
	}
	exact := digits <= 15
	if i < len(s) && s[i] == '.' {
		i++
		if i >= len(s) || !isDigit(s[i]) {
			return 0, i, false
		}
		i = skipDigits(poller, s, i)
		exact = false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if i >= len(s) || !isDigit(s[i]) {
			return 0, i, false
		}
		i = skipDigits(poller, s, i)
		exact = false
	}
	if !exact {
		return numconv.ParseValidatedDecimal(poller, string(s[start:i])), i, true
	}
	f := float64(n)
	if neg {
		f = -f
	}
	return f, i, true
}

// skipNumber scans a number at i without computing its value.
func skipNumber(poller poll.Poller, s wtf8.String, i int) (int, bool) {
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i >= len(s) || !isDigit(s[i]) {
		return i, false
	}
	if s[i] == '0' {
		i++
	} else {
		i = skipDigits(poller, s, i+1)
	}
	if i < len(s) && s[i] == '.' {
		i++
		if i >= len(s) || !isDigit(s[i]) {
			return i, false
		}
		i = skipDigits(poller, s, i+1)
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if i >= len(s) || !isDigit(s[i]) {
			return i, false
		}
		i = skipDigits(poller, s, i+1)
	}
	return i, true
}

// scanStep is the number of bytes that a scan of a long token or run of white space covers
// between two calls of its poll function.
const scanStep = 1 << 16

// skipDigits returns the end of the run of digits in s from i, calling poller between the steps of
// a long run.
func skipDigits(poller poll.Poller, s wtf8.String, i int) int {
	for {
		end := i + min(scanStep, len(s)-i)
		for i < end && isDigit(s[i]) {
			i++
		}
		if i < end || i == len(s) {
			return i
		}
		if poller != nil {
			poller.Poll()
		}
	}
}

// scanString scans a string whose opening quote is at i and returns its contents.
// The contents of a string without escapes are a substring of s, and sliced is true.
// Otherwise they are built in b, which [scanString] resets first, and sliced is false.
// poller is as for [scanNumber].
func scanString(poller poll.Poller, s wtf8.String, i int, b *wtf8.Buffer) (wtf8.String, int, bool, bool) {
	start := i + 1
	i = start
	for i < len(s) {
		end := i + min(scanStep, len(s)-i)
		for i < end {
			c := s[i]
			if c == '"' {
				return s[start:i], i + 1, true, true
			}
			if c < 0x20 {
				return "", i, false, false
			}
			if c == '\\' {
				goto escaped
			}
			i++
		}
		if i < len(s) && poller != nil {
			poller.Poll()
		}
	}
	return "", i, false, false

escaped:
	// The string has escapes. b joins the halves of a pair that an escape and the text around it form.
	b.Reset()
	writePolled := func(chunk wtf8.String) {
		for part := range wtf8.Chunks(poller, chunk, scanStep) {
			b.WriteString(part)
		}
	}
	writePolled(s[start:i])
	var pace poll.Pacer
	for {
		run := i
		for i < len(s) && s[i] != '"' && s[i] != '\\' && s[i] >= 0x20 {
			i++
			pace.Step(poller)
		}
		if i >= len(s) || s[i] < 0x20 {
			return "", i, false, false
		}
		writePolled(s[run:i])
		if s[i] == '"' {
			return b.String(), i + 1, false, true
		}
		escape := i
		i++
		if i >= len(s) {
			return "", i, false, false
		}
		c := s[i]
		switch c {
		case '"', '\\', '/':
			b.WriteByte(c)
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			var u uint16
			for range 4 {
				i++
				if i >= len(s) {
					return "", i, false, false
				}
				d := numconv.DigitValue(s[i])
				if d >= 16 {
					return "", i, false, false
				}
				u = u<<4 | uint16(d)
			}
			b.WriteUnit(u)
		default:
			return "", i, false, false
		}
		i++
		pace.Steps(poller, i-escape)
	}
}

// skipString scans a string whose opening quote is at i without building its contents.
func skipString(poller poll.Poller, s wtf8.String, i int) (int, bool) {
	i++
	var pace poll.Pacer
	for i < len(s) {
		start := i
		switch c := s[i]; {
		case c == '"':
			return i + 1, true
		case c < 0x20:
			return i, false
		case c == '\\':
			i++
			if i >= len(s) {
				return i, false
			}
			switch s[i] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			case 'u':
				for range 4 {
					i++
					if i >= len(s) || numconv.DigitValue(s[i]) >= 16 {
						return i, false
					}
				}
			default:
				return i, false
			}
		}
		i++
		pace.Steps(poller, i-start)
	}
	return i, false
}

// valid reports whether s is a single JSON primitive value. When it is not, it also returns the
// index at which the grammar fails. poller, which may be nil, is called now and then during a long
// scan and may stop it by panicking.
func valid(poller poll.Poller, s wtf8.String) (int, bool) {
	if len(s) == 0 {
		return 0, false
	}
	var i int
	var ok bool
	switch s[0] {
	case '"':
		i, ok = skipString(poller, s, 0)
	case 't':
		i, ok = scanLiteral(s, 0, "true")
	case 'f':
		i, ok = scanLiteral(s, 0, "false")
	case 'n':
		i, ok = scanLiteral(s, 0, "null")
	default:
		i, ok = skipNumber(poller, s, 0)
	}
	if !ok {
		return i, false
	}
	return i, i == len(s)
}

const hexDigits = "0123456789abcdef"

// plain says which bytes [appendQuote] copies as they are.
// 0xED is excluded because it may start a lone surrogate.
var plain = func() (t [256]bool) {
	for c := 0x20; c < 0x100; c++ {
		t[c] = c != '"' && c != '\\' && c != 0xED
	}
	return t
}()

// appendQuote implements QuoteJSONString for the string s and appends the result to dst.
func appendQuote(dst []byte, s wtf8.String) []byte {
	dst = append(dst, '"')
	dst = appendEscaped(dst, s)
	return append(dst, '"')
}

// appendEscaped appends the string s to dst as QuoteJSONString escapes it,
// without the quotes.
func appendEscaped(dst []byte, s wtf8.String) []byte {
	run := 0
	for i := 0; i < len(s); {
		if plain[s[i]] {
			i++
			continue
		}
		c := s[i]
		if c == 0xED {
			// A lone surrogate is ED A0..BF xx. A well-formed character never starts with ED
			// followed by A0 or more.
			if s[i+1] < 0xA0 {
				i++
				continue
			}
			dst = append(dst, s[run:i]...)
			r, _ := wtf8.DecodeRune(s[i:])
			dst = append(dst, '\\', 'u', hexDigits[r>>12], hexDigits[r>>8&0xf], hexDigits[r>>4&0xf], hexDigits[r&0xf])
			i += 3
			run = i
			continue
		}
		dst = append(dst, s[run:i]...)
		switch c {
		case '"':
			dst = append(dst, '\\', '"')
		case '\\':
			dst = append(dst, '\\', '\\')
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\f':
			dst = append(dst, '\\', 'f')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		}
		i++
		run = i
	}
	return append(dst, s[run:]...)
}
