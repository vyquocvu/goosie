// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math/big"
	"math/bits"
	"strconv"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// maxDisplayString is the length in bytes up to which a message shows a string.
const maxDisplayString = 1 << 10

// DisplayString is agent.DisplayString.
func DisplayString(v Value) string {
	if ValidateExec {
		CheckValue(v)
	}
	o := v.o
	if o == nil {
		return "undefined"
	}
	if o == numberObject {
		return string(numconv.NumberToString(v.n))
	}
	switch o.kind {
	case KindNull:
		return "null"
	case KindFalse:
		return "false"
	case KindTrue:
		return "true"
	case KindString:
		return wtf8.DisplayUTF8(v.String())
	case KindSymbol:
		return "Symbol(" + wtf8.DisplayUTF8(ObjectRawString(o)) + ")"
	case KindBigInt:
		return displayBigInt(v)
	case KindArray:
		return "[object Array]"
	}
	if o.fn != nil {
		return "[object Function]"
	}
	return "[object Object]"
}

// maxDisplayBigIntBits is the number of bits up to which a message shows every digit of a BigInt.
const maxDisplayBigIntBits = 1 << 12

// displayBigInt describes the BigInt v for messages. A long one is shown as its leading
// hexadecimal digits and its number of bits, which take no division to find.
func displayBigInt(v Value) string {
	if i, ok := v.BigInt64(); ok {
		return strconv.FormatInt(i, 10)
	}
	x := v.BigInt()
	n := x.BitLen()
	if n <= maxDisplayBigIntBits {
		return string(numconv.FormatBigInt(nil, x, 10))
	}
	// The shift is a multiple of 4, so the digits are those of x.
	shift := uint(n-64) &^ 3
	words := x.Bits()
	lo := extractBigIntBits64(words, shift)
	hi := extractBigIntBits64(words, shift+64)
	var buf [64]byte
	b := buf[:0]
	if x.Sign() < 0 {
		b = append(b, '-')
	}
	b = append(b, "0x"...)
	if hi != 0 {
		const hexDigits = "0123456789abcdef"
		b = append(b, hexDigits[hi])
		for s := 60; s >= 0; s -= 4 {
			b = append(b, hexDigits[(lo>>s)&0xf])
		}
	} else {
		b = strconv.AppendUint(b, lo, 16)
	}
	b = append(b, "... ("...)
	b = strconv.AppendInt(b, int64(n), 10)
	b = append(b, " bits)"...)
	return string(b)
}

func extractBigIntBits64(words []big.Word, bitOff uint) uint64 {
	const wordBits = bits.UintSize
	w := int(bitOff / wordBits)
	s := bitOff % wordBits
	var v uint64
	if wordBits == 64 {
		if w < len(words) {
			v = uint64(words[w]) >> s
		}
		if s != 0 && w+1 < len(words) {
			v |= uint64(words[w+1]) << (64 - s)
		}
		return v
	}
	if w < len(words) {
		v = uint64(words[w]) >> s
	}
	if w+1 < len(words) {
		v |= uint64(words[w+1]) << (32 - s)
	}
	if s != 0 && w+2 < len(words) {
		v |= uint64(words[w+2]) << (64 - s)
	}
	return v
}

// Clip returns s, or its longest prefix that ends at a character boundary and leaves room for
// the suffix within max bytes, followed by the suffix.
func Clip[S ~string](s S, max int, suffix S) S {
	if len(s) <= max {
		return s
	}
	i := max - len(suffix)
	for k := 0; k < 3 && i > 0 && !utf8.RuneStart(s[i]); k++ {
		i--
	}
	return s[:i] + suffix
}
