// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package shortstrings_test

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestUnitAt(t *testing.T) {
	cases := []struct {
		text  wtf8.String
		units []uint16
	}{
		{
			text:  "a😀日",
			units: []uint16{'a', 0xd83d, 0xde00, 0x65e5},
		},
		{
			text:  "é日a",
			units: []uint16{0xe9, 0x65e5, 'a'},
		},
		{
			text:  "😀😀",
			units: []uint16{0xd83d, 0xde00, 0xd83d, 0xde00},
		},
		{
			text:  "\U00010000\U0010ffff",
			units: []uint16{0xd800, 0xdc00, 0xdbff, 0xdfff},
		},
		{
			text:  "\xed\xa0\x80",
			units: []uint16{0xd800},
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.text), func(t *testing.T) {
			data := shortstrings.Pack(tc.text)
			for i, want := range tc.units {
				if got := shortstrings.UnitAt(data, i); got != want {
					t.Errorf("UnitAt(%d) = %x, want %x", i, got, want)
				}
			}
		})
	}
}

func TestLen(t *testing.T) {
	for _, tc := range []struct {
		text wtf8.String
		want int
	}{
		{
			text: "",
			want: 0,
		},
		{
			text: "abcdefgh",
			want: 8,
		},
		{
			text: "\x00é日",
			want: 3,
		},
		{
			text: "😀😀",
			want: 4,
		},
		{
			text: "\xed\xa0\x80",
			want: 1,
		},
	} {
		if got := shortstrings.Len(shortstrings.Pack(tc.text), len(tc.text)); got != tc.want {
			t.Errorf("Len(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

func TestSlice(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  wtf8.String
		start int
		end   int
		want  wtf8.String
	}{
		{
			name:  "ASCII with NUL",
			text:  "ab\x00cdefg",
			start: 1,
			end:   4,
			want:  "b\x00c",
		},
		{
			name:  "full payload",
			text:  "abcdefgh",
			start: 0,
			end:   8,
			want:  "abcdefgh",
		},
		{
			name:  "empty inside pair",
			text:  "😀",
			start: 1,
			end:   1,
			want:  "",
		},
		{
			name:  "multibyte boundaries",
			text:  "é日a",
			start: 1,
			end:   3,
			want:  "日a",
		},
		{
			name:  "high surrogate",
			text:  "a😀日",
			start: 1,
			end:   2,
			want:  "\xed\xa0\xbd",
		},
		{
			name:  "low surrogate and suffix",
			text:  "a😀日",
			start: 2,
			end:   4,
			want:  "\xed\xb8\x80日",
		},
		{
			name:  "whole pair",
			text:  "😀😀",
			start: 0,
			end:   2,
			want:  "😀",
		},
		{
			name:  "both boundaries split pairs",
			text:  "😀😀",
			start: 1,
			end:   3,
			want:  "\xed\xb8\x80\xed\xa0\xbd",
		},
		{
			name:  "existing lone surrogate",
			text:  "\xed\xa0\x80x",
			start: 0,
			end:   1,
			want:  "\xed\xa0\x80",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, n := shortstrings.Slice(shortstrings.Pack(tc.text), tc.start, tc.end)
			if data != shortstrings.Pack(tc.want) || n != len(tc.want) {
				t.Errorf("Slice() = (%#x, %d), want (%#x, %d)", data, n, shortstrings.Pack(tc.want), len(tc.want))
			}
		})
	}
}

func TestSearch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		text      wtf8.String
		pattern   wtf8.String
		from      int
		wantIndex int
		wantLast  int
	}{
		{
			name:      "repeated ASCII",
			text:      "ababa",
			pattern:   "ba",
			from:      2,
			wantIndex: 3,
			wantLast:  1,
		},
		{
			name:      "full payload",
			text:      "abcdefgh",
			pattern:   "abcdefgh",
			from:      8,
			wantIndex: -1,
			wantLast:  0,
		},
		{
			name:      "padding is not content",
			text:      "a\x00",
			pattern:   "\x00\x00",
			from:      0,
			wantIndex: -1,
			wantLast:  -1,
		},
		{
			name:      "empty at end",
			text:      "é",
			pattern:   "",
			from:      1,
			wantIndex: 1,
			wantLast:  1,
		},
		{
			name:      "multibyte offsets",
			text:      "é日é",
			pattern:   "é",
			from:      1,
			wantIndex: 2,
			wantLast:  0,
		},
		{
			name:      "whole pair from low surrogate",
			text:      "😀😀",
			pattern:   "😀",
			from:      1,
			wantIndex: 2,
			wantLast:  0,
		},
		{
			name:      "high surrogate",
			text:      "😀😀",
			pattern:   "\xed\xa0\xbd",
			from:      1,
			wantIndex: 2,
			wantLast:  0,
		},
		{
			name:      "low surrogate",
			text:      "😀😀",
			pattern:   "\xed\xb8\x80",
			from:      1,
			wantIndex: 1,
			wantLast:  1,
		},
		{
			name:      "both boundaries split pairs",
			text:      "😀😀",
			pattern:   "\xed\xb8\x80\xed\xa0\xbd",
			from:      1,
			wantIndex: 1,
			wantLast:  1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, sub := shortstrings.Pack(tc.text), shortstrings.Pack(tc.pattern)
			if got := shortstrings.Index(data, len(tc.text), sub, len(tc.pattern), tc.from); got != tc.wantIndex {
				t.Errorf("Index() = %d, want %d", got, tc.wantIndex)
			}
			if got := shortstrings.LastIndex(data, len(tc.text), sub, len(tc.pattern), tc.from); got != tc.wantLast {
				t.Errorf("LastIndex() = %d, want %d", got, tc.wantLast)
			}
		})
	}
}

func TestConcat(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  wtf8.String
		right wtf8.String
		want  wtf8.String
		fits  bool
	}{
		{
			name:  "NUL",
			left:  "ab\x00",
			right: "cd",
			want:  "ab\x00cd",
			fits:  true,
		},
		{
			name:  "full payload",
			left:  "abcd",
			right: "efgh",
			want:  "abcdefgh",
			fits:  true,
		},
		{
			name:  "empty after full payload",
			left:  "abcdefgh",
			right: "",
			want:  "abcdefgh",
			fits:  true,
		},
		{
			name:  "join fills payload",
			left:  "ab\xed\xa0\xbd",
			right: "\xed\xb8\x80cd",
			want:  "ab😀cd",
			fits:  true,
		},
		{
			name:  "unpaired boundary",
			left:  "ab\xed\xa0\xbd",
			right: "\xed\xa0\xbd",
			want:  "ab\xed\xa0\xbd\xed\xa0\xbd",
			fits:  true,
		},
		{
			name:  "overflow without join",
			left:  "abcde",
			right: "fghi",
			fits:  false,
		},
		{
			name:  "overflow even with join",
			left:  "abc\xed\xa0\xbd",
			right: "\xed\xb8\x80def",
			fits:  false,
		},
		{
			name:  "minimum pair",
			left:  "\xed\xa0\x80",
			right: "\xed\xb0\x80",
			want:  "\U00010000",
			fits:  true,
		},
		{
			name:  "maximum pair",
			left:  "\xed\xaf\xbf",
			right: "\xed\xbf\xbf",
			want:  "\U0010ffff",
			fits:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, n, ok := shortstrings.Concat(shortstrings.Pack(tc.left), len(tc.left), shortstrings.Pack(tc.right), len(tc.right))
			if ok != tc.fits {
				t.Errorf("Concat() fits = %t, want %t", ok, tc.fits)
			}
			if ok && tc.fits && (data != shortstrings.Pack(tc.want) || n != len(tc.want)) {
				t.Errorf("Concat() = (%#x, %d), want (%#x, %d)", data, n, shortstrings.Pack(tc.want), len(tc.want))
			}
		})
	}
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  wtf8.String
		right wtf8.String
		want  int
	}{
		{
			name:  "equal full payload",
			left:  "abcdefgh",
			right: "abcdefgh",
			want:  0,
		},
		{
			name:  "empty prefix",
			left:  "",
			right: "z",
			want:  -1,
		},
		{
			name:  "NUL prefix",
			left:  "a",
			right: "a\x00",
			want:  -1,
		},
		{
			name:  "last byte",
			left:  "abcdefgz",
			right: "abcdefgh",
			want:  1,
		},
		{
			name:  "continuation byte",
			left:  "é",
			right: "ê",
			want:  -1,
		},
		{
			name:  "BMP after supplementary",
			left:  "\ue000",
			right: "😀",
			want:  1,
		},
		{
			name:  "supplementary before low surrogate",
			left:  "😀",
			right: "\xed\xb0\x80",
			want:  -1,
		},
		{
			name:  "high surrogate prefix",
			left:  "\xed\xa0\xbd",
			right: "😀",
			want:  -1,
		},
		{
			name:  "different supplementary leads",
			left:  "\U00010000",
			right: "\U0010ffff",
			want:  -1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortstrings.Compare(shortstrings.Pack(tc.left), len(tc.left), shortstrings.Pack(tc.right), len(tc.right)); got != tc.want {
				t.Errorf("Compare() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestWellFormed(t *testing.T) {
	for _, tc := range []struct {
		name       string
		text       wtf8.String
		wellFormed bool
		repaired   wtf8.String
	}{
		{
			name:       "ASCII with NUL",
			text:       "ab\x00cdefg",
			wellFormed: true,
			repaired:   "ab\x00cdefg",
		},
		{
			name:       "BMP before surrogates",
			text:       "\ud7ff日",
			wellFormed: true,
			repaired:   "\ud7ff日",
		},
		{
			name:       "supplementary pairs",
			text:       "😀😀",
			wellFormed: true,
			repaired:   "😀😀",
		},
		{
			name:       "lone surrogate at end",
			text:       "abcde\xed\xa0\x80",
			wellFormed: false,
			repaired:   "abcde�",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := shortstrings.Pack(tc.text)
			if got := shortstrings.IsWellFormed(data); got != tc.wellFormed {
				t.Errorf("IsWellFormed() = %t, want %t", got, tc.wellFormed)
			}
			if got, want := shortstrings.ToWellFormed(data), shortstrings.Pack(tc.repaired); got != want {
				t.Errorf("ToWellFormed() = %#x, want %#x", got, want)
			}
		})
	}
}

func TestCodePointAt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  wtf8.String
		index int
		want  rune
	}{
		{
			name:  "ASCII",
			text:  "ab",
			index: 1,
			want:  'b',
		},
		{
			name:  "lone high surrogate",
			text:  "\xed\xa0\x80日",
			index: 0,
			want:  0xd800,
		},
		{
			name:  "pair after multibyte prefix",
			text:  "é😀",
			index: 1,
			want:  0x1f600,
		},
		{
			name:  "low surrogate of later pair",
			text:  "😀😀",
			index: 3,
			want:  0xde00,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortstrings.CodePointAt(shortstrings.Pack(tc.text), tc.index); got != tc.want {
				t.Errorf("CodePointAt() = %#x, want %#x", got, tc.want)
			}
		})
	}
}

func TestASCIICase(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  wtf8.String
		upper wtf8.String
		lower wtf8.String
	}{
		{
			name:  "letter boundaries",
			text:  "@AZ[`az{",
			upper: "@AZ[`AZ{",
			lower: "@az[`az{",
		},
		{
			name:  "NUL and padding",
			text:  "a\x00Z\t",
			upper: "A\x00Z\t",
			lower: "a\x00z\t",
		},
		{
			name:  "maximum ASCII byte",
			text:  "\x7faZ",
			upper: "\x7fAZ",
			lower: "\x7faz",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := shortstrings.Pack(tc.text)
			if got, want := shortstrings.ToUpperASCII(data), shortstrings.Pack(tc.upper); got != want {
				t.Errorf("ToUpperASCII() = %#x, want %#x", got, want)
			}
			if got, want := shortstrings.ToLowerASCII(data), shortstrings.Pack(tc.lower); got != want {
				t.Errorf("ToLowerASCII() = %#x, want %#x", got, want)
			}
		})
	}
}

func TestTrimASCII(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  wtf8.String
		start bool
		end   bool
		want  wtf8.String
	}{
		{
			name:  "both ends",
			text:  " \tfoo \r\n",
			start: true,
			end:   true,
			want:  "foo",
		},
		{
			name:  "all whitespace",
			text:  "\t\n\v\f\r ",
			start: true,
			end:   true,
			want:  "",
		},
		{
			name:  "prefix only",
			text:  "\tfoo\r ",
			start: true,
			end:   false,
			want:  "foo\r ",
		},
		{
			name:  "suffix only",
			text:  "\tfoo\r ",
			start: false,
			end:   true,
			want:  "\tfoo",
		},
		{
			name:  "unchanged full payload",
			text:  "abcdefgh",
			start: true,
			end:   true,
			want:  "abcdefgh",
		},
		{
			name:  "NUL is content",
			text:  " \x00 ",
			start: true,
			end:   true,
			want:  "\x00",
		},
		{
			name:  "controls outside whitespace range",
			text:  "\x08A\x0e",
			start: true,
			end:   true,
			want:  "\x08A\x0e",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, n := shortstrings.TrimASCII(shortstrings.Pack(tc.text), len(tc.text), tc.start, tc.end)
			if data != shortstrings.Pack(tc.want) || n != len(tc.want) {
				t.Errorf("TrimASCII() = (%#x, %d), want (%#x, %d)", data, n, shortstrings.Pack(tc.want), len(tc.want))
			}
		})
	}
}

func TestRepeat(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  wtf8.String
		count int
		want  wtf8.String
		fits  bool
	}{
		{
			name:  "zero count",
			text:  "abcdefgh",
			count: 0,
			want:  "",
			fits:  true,
		},
		{
			name:  "empty input",
			text:  "",
			count: math.MaxInt,
			want:  "",
			fits:  true,
		},
		{
			name:  "one copy",
			text:  "😀",
			count: 1,
			want:  "😀",
			fits:  true,
		},
		{
			name:  "full payload",
			text:  "ab",
			count: 4,
			want:  "abababab",
			fits:  true,
		},
		{
			name:  "NUL content",
			text:  "\x00",
			count: 3,
			want:  "\x00\x00\x00",
			fits:  true,
		},
		{
			name:  "Unicode with padding",
			text:  "é",
			count: 3,
			want:  "ééé",
			fits:  true,
		},
		{
			name:  "overflow",
			text:  "abc",
			count: 3,
			fits:  false,
		},
		{
			name:  "huge count",
			text:  "ab",
			count: math.MaxInt,
			fits:  false,
		},
		{
			name:  "surrogate join still exceeds capacity",
			text:  "\xed\xb0\x80\xed\xa0\x80",
			count: 2,
			fits:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, n, ok := shortstrings.Repeat(shortstrings.Pack(tc.text), len(tc.text), tc.count)
			if ok != tc.fits {
				t.Errorf("Repeat() fits = %t, want %t", ok, tc.fits)
			}
			if ok && tc.fits && (data != shortstrings.Pack(tc.want) || n != len(tc.want)) {
				t.Errorf("Repeat() = (%#x, %d), want (%#x, %d)", data, n, shortstrings.Pack(tc.want), len(tc.want))
			}
		})
	}
}

func TestParseShortFloat(t *testing.T) {
	for _, tc := range []struct {
		in   wtf8.String
		want float64
		ok   bool
	}{
		{"", 0, false},
		{"-", 0, false},
		{"+", 0, false},
		{".", 0, false},
		{"-.", 0, false},
		{"+.", 0, false},
		{"1..2", 0, false},
		{"..5", 0, false},
		{"0", 0, true},
		{"-0", math.Copysign(0, -1), true},
		{"-0.0", math.Copysign(0, -1), true},
		{"+0.0", 0, true},
		{".5", 0.5, true},
		{"-.5", -0.5, true},
		{"+.5", 0.5, true},
		{"5.", 5, true},
		{"-5.", -5, true},
		{"12345.67", 12345.67, true},
		{"-1234.56", -1234.56, true},
		{".1234567", 0.1234567, true},
		{"12345678", 12345678, true},
		{" 1.5", 0, false},
		{"1.5 ", 0, false},
		{"1e5", 0, false},
		{"0x10", 0, false},
		{"\xc3\xa9", 0, false},
	} {
		got, ok := shortstrings.ParseShortFloat(shortstrings.Pack(tc.in), len(tc.in))
		if ok != tc.ok || (ok && math.Float64bits(got) != math.Float64bits(tc.want)) {
			t.Errorf("ParseShortFloat(%q) = (%v [%#x], %t), want (%v [%#x], %t)",
				tc.in, got, math.Float64bits(got), ok, tc.want, math.Float64bits(tc.want), tc.ok)
		}
	}
}
