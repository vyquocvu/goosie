// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// SetArithLeafWords sets the size of the steps of MulBigInt and QuoRemBigInt, and returns a
// function that restores it.
func SetArithLeafWords(n int) func() {
	old := arithLeafWords
	arithLeafWords = n
	return func() {
		arithLeafWords = old
	}
}

func ApproxReciprocal(y *big.Int) *big.Int {
	return approxReciprocal(nil, y)
}

// NumberToRadixStringRef formats n using the reference big.Rat algorithm.
func NumberToRadixStringRef(n float64, radix int) wtf8.String {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	if n < 0 {
		return "-" + NumberToRadixStringRef(-n, radix)
	}
	if n <= MaxSafeInteger && math.Trunc(n) == n {
		return wtf8.String(strconv.FormatUint(uint64(n), radix))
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

// Pow2BitLenExceeds exports pow2BitLenExceeds for testing.
func Pow2BitLenExceeds(n, k, lead, maxBits int) bool {
	return pow2BitLenExceeds(n, k, lead, maxBits)
}

// Pow2WordCount exports pow2WordCount for testing.
func Pow2WordCount(digitLen, shift, wordBits int, maxInt uint64) (int, bool) {
	return pow2WordCount(digitLen, shift, wordBits, maxInt)
}
