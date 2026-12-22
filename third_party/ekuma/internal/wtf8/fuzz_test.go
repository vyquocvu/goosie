// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package wtf8_test

import (
	"encoding/binary"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func unitsFromBytes(b []byte) []uint16 {
	n := len(b) / 2
	out := make([]uint16, n)
	for i := range n {
		out[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return out
}

func unitsWellFormed(u []uint16) bool {
	for i := 0; i < len(u); i++ {
		r := rune(u[i])
		if wtf8.IsHighSurrogate(r) {
			if i+1 >= len(u) || !wtf8.IsLowSurrogate(rune(u[i+1])) {
				return false
			}
			i++
		} else if wtf8.IsLowSurrogate(r) {
			return false
		}
	}
	return true
}

func FuzzWTF8(f *testing.F) {
	f.Add("hello", "world", []byte{0x00, 0xD8}, []byte{0x00, 0xDC}, uint16(0), uint16(1))
	f.Add("日本語", "😀", []byte{0x3D, 0xD8, 0x00, 0xDE}, []byte{0x00, 0xD8, 0x41, 0x00}, uint16(1), uint16(2))
	f.Add("\xff\xfe\x80", "\xed\xa0\x80", []byte{0x00, 0xDC, 0x00, 0xD8}, []byte{0xFF, 0xDF}, uint16(0), uint16(2))
	f.Add("", "", []byte{}, []byte{0x3D, 0xD8, 0x00, 0xDE, 0x00, 0xD8}, uint16(0), uint16(3))

	f.Fuzz(func(t *testing.T, rawA, rawB string, u16A, u16B []byte, idx1, idx2 uint16) {
		if len(rawA) > 4<<10 || len(rawB) > 4<<10 || len(u16A) > 4<<10 || len(u16B) > 4<<10 {
			t.Skip("too long")
		}

		// Arbitrary byte strings converted via FromValidUTF8 must be canonical and well-formed.
		for _, raw := range []string{rawA, rawB} {
			s := wtf8.FromValidUTF8(nil, raw)
			if !wtf8.IsCanonical(s) {
				t.Errorf("FromValidUTF8(%q) is not canonical", raw)
			}
			if !wtf8.IsWellFormed(nil, s) {
				t.Errorf("FromValidUTF8(%q) is not well-formed", raw)
			}
			if got := wtf8.ToValidUTF8(nil, s); got != string(s) || !utf8.ValidString(got) {
				t.Errorf("ToValidUTF8(FromValidUTF8(%q)) = %q, want %q", raw, got, string(s))
			}
		}

		unitsA := unitsFromBytes(u16A)
		unitsB := unitsFromBytes(u16B)
		a := wtf8.FromUTF16(unitsA)
		b := wtf8.FromUTF16(unitsB)

		if !wtf8.IsCanonical(a) {
			t.Fatalf("FromUTF16(a) is not canonical: %x", unitsA)
		}
		if !wtf8.IsCanonical(b) {
			t.Fatalf("FromUTF16(b) is not canonical: %x", unitsB)
		}
		if got := wtf8.Len(nil, a); got != len(unitsA) {
			t.Errorf("Len(a) = %d, want %d", got, len(unitsA))
		}
		if got := wtf8.AppendUTF16(nil, a); !slices.Equal(got, unitsA) {
			t.Errorf("AppendUTF16(a) = %x, want %x", got, unitsA)
		}

		wantWF := unitsWellFormed(unitsA)
		if gotWF := wtf8.IsWellFormed(nil, a); gotWF != wantWF {
			t.Errorf("IsWellFormed(a) = %v, want %v", gotWF, wantWF)
		}
		validUTF8 := wtf8.ToValidUTF8(nil, a)
		if !utf8.ValidString(validUTF8) {
			t.Errorf("ToValidUTF8(a) produced invalid UTF-8")
		}
		if wantWF && validUTF8 != string(a) {
			t.Errorf("ToValidUTF8(well-formed a) = %q, want %q", validUTF8, string(a))
		}

		// Forward DecodeRune and backward DecodeLastRune must match and agree with CountCodePoints.
		var fwd []rune
		for rest := a; len(rest) > 0; {
			r, size := wtf8.DecodeRune(rest)
			if size <= 0 || size > len(rest) {
				t.Fatalf("DecodeRune returned invalid size %d for len %d", size, len(rest))
			}
			fwd = append(fwd, r)
			rest = rest[size:]
		}
		if got := wtf8.CountCodePoints(a); got != len(fwd) {
			t.Errorf("CountCodePoints(a) = %d, want %d", got, len(fwd))
		}
		var rev []rune
		for rest := a; len(rest) > 0; {
			r, size := wtf8.DecodeLastRune(rest)
			if size <= 0 || size > len(rest) {
				t.Fatalf("DecodeLastRune returned invalid size %d for len %d", size, len(rest))
			}
			rev = append(rev, r)
			rest = rest[:len(rest)-size]
		}
		slices.Reverse(rev)
		if !slices.Equal(fwd, rev) {
			t.Errorf("DecodeRune vs DecodeLastRune mismatch: %x vs %x", fwd, rev)
		}

		// Seek, At, and Slice invariants across UTF-16 code-unit indices.
		start := int(idx1) % (len(unitsA) + 1)
		end := int(idx2) % (len(unitsA) + 1)
		if start > end {
			start, end = end, start
		}
		pStart := wtf8.Seek(a, wtf8.Pos{}, start)
		pEnd := wtf8.Seek(a, pStart, end)
		if start < len(unitsA) {
			if got := wtf8.At(a, pStart); got != unitsA[start] {
				t.Errorf("At(a, %d) = %04x, want %04x", start, got, unitsA[start])
			}
		}
		sub, _ := wtf8.Slice(a, pStart, pEnd)
		if !wtf8.IsCanonical(sub) {
			t.Errorf("Slice(a, %d, %d) is not canonical", start, end)
		}
		if got := wtf8.AppendUTF16(nil, sub); !slices.Equal(got, unitsA[start:end]) {
			t.Errorf("AppendUTF16(Slice(a, %d, %d)) = %x, want %x", start, end, got, unitsA[start:end])
		}

		// Surrogate-pair concatenation and joining invariants.
		wantJoins := len(unitsA) > 0 && len(unitsB) > 0 &&
			wtf8.IsHighSurrogate(rune(unitsA[len(unitsA)-1])) &&
			wtf8.IsLowSurrogate(rune(unitsB[0]))
		if gotJoins := wtf8.JoinsPair(a, b); gotJoins != wantJoins {
			t.Errorf("JoinsPair(a, b) = %v, want %v", gotJoins, wantJoins)
		}
		joined := wtf8.Concat(nil, a, b)
		if !wtf8.IsCanonical(joined) {
			t.Errorf("Concat(a, b) is not canonical")
		}
		wantUnits := append(slices.Clone(unitsA), unitsB...)
		if got := wtf8.AppendUTF16(nil, joined); !slices.Equal(got, wantUnits) {
			t.Errorf("AppendUTF16(Concat(a, b)) = %x, want %x", got, wantUnits)
		}
		if got := wtf8.Len(nil, joined); got != len(wantUnits) {
			t.Errorf("Len(Concat(a, b)) = %d, want %d", got, len(wantUnits))
		}

		var buf wtf8.Buffer
		buf.WriteString(a)
		buf.WriteString(b)
		if got := buf.String(); got != joined {
			t.Errorf("Buffer concat = %x, want %x", string(got), string(joined))
		}
		var bld wtf8.Builder
		bld.WriteString(a)
		bld.WriteString(b)
		if got := bld.String(); got != joined {
			t.Errorf("Builder concat = %x, want %x", string(got), string(joined))
		}
	})
}
