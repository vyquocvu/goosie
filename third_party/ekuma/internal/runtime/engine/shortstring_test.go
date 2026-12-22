// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"math"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func BenchmarkShortString(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, s := range []wtf8.String{"abc", "abcdefgh", "é日", "😀😀"} {
		b.Run(string(s), func(b *testing.B) {
			v := cx.NewString(s)
			b.Run("New", func(b *testing.B) {
				for b.Loop() {
					cx.NewString(s)
				}
			})
			b.Run("Equal", func(b *testing.B) {
				other := cx.NewString(s)
				for b.Loop() {
					heap.IsStrictlyEqual(nil, v, other)
				}
			})
			b.Run("DifferentLength", func(b *testing.B) {
				other := cx.NewString("ab")
				for b.Loop() {
					heap.IsStrictlyEqual(nil, v, other)
				}
			})
			b.Run("Length", func(b *testing.B) {
				for b.Loop() {
					v.StringLength()
				}
			})
			b.Run("UnitAt", func(b *testing.B) {
				for b.Loop() {
					v.UnitAt(nil, 1)
				}
			})
		})
	}
}

func BenchmarkShortStringSubstring(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, s := range []wtf8.String{"abcdefgh", "é日a", "😀😀"} {
		b.Run(string(s), func(b *testing.B) {
			v := cx.NewString(s)
			b.Run("Value", func(b *testing.B) {
				for b.Loop() {
					cx.Substring(v, 1, 3)
				}
			})
			b.Run("String", func(b *testing.B) {
				for b.Loop() {
					v.Substring(nil, 1, 3)
				}
			})
		})
	}
}

func TestSubstringEquals(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, tc := range []struct {
		name          string
		text          wtf8.String
		pattern       wtf8.String
		start         int
		end           int
		internPattern bool
		want          bool
	}{
		{
			name:    "packed equality",
			text:    "ab\x00c",
			pattern: "ab\x00",
			start:   0,
			end:     3,
			want:    true,
		},
		{
			name:    "trailing NUL",
			text:    "ab\x00c",
			pattern: "ab\x00",
			start:   0,
			end:     2,
			want:    false,
		},
		{
			name:    "payload mismatch",
			text:    "abcd",
			pattern: "ac",
			start:   0,
			end:     2,
			want:    false,
		},
		{
			name:          "interned pattern",
			text:          "😀a",
			pattern:       "\xed\xa0\xbd",
			start:         0,
			end:           1,
			internPattern: true,
			want:          true,
		},
		{
			name:          "oversized interned pattern",
			text:          "abcdefgh",
			pattern:       "日日日",
			start:         0,
			end:           3,
			internPattern: true,
			want:          false,
		},
		{
			name:    "long receiver",
			text:    "abcdefghijk",
			pattern: "bc",
			start:   1,
			end:     3,
			want:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := cx.NewString(tc.text)
			pattern := cx.NewString(tc.pattern)
			if tc.internPattern {
				pattern = heap.ObjectValue(cx.Intern(tc.pattern))
			}
			if got := v.SubstringEquals(nil, tc.start, tc.end, pattern); got != tc.want {
				t.Errorf("SubstringEquals() = %t, want %t", got, tc.want)
			}
		})
	}
}

func BenchmarkShortStringLeadingSurrogate(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	v := cx.NewString("😀😀")
	for b.Loop() {
		v.UnitAt(nil, 0)
	}
}

func TestCodePointAtCachedLowSurrogate(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	const prefixUnits = 90
	v := cx.NewString(wtf8.String(strings.Repeat("日", prefixUnits) + "😀"))
	if got := v.CodePointAt(nil, prefixUnits+1); got != 0xde00 {
		t.Errorf("CodePointAt(low) = %#x, want %#x", got, 0xde00)
	}
	if got := v.CodePointAt(nil, prefixUnits); got != 0x1f600 {
		t.Errorf("CodePointAt(lead) = %#x, want %#x", got, 0x1f600)
	}
}

func TestStringValueBoundaries(t *testing.T) {
	cx := newTestContext(t)
	for _, tc := range []struct {
		name string
		src  string
		want wtf8.String
	}{
		{
			name: "empty",
			src:  `""`,
			want: "",
		},
		{
			name: "ASCII",
			src:  `String.fromCharCode(120)`,
			want: "x",
		},
		{
			name: "literal at byte limit",
			src:  `"abc\0defg"`,
			want: "abc\x00defg",
		},
		{
			name: "boxed string",
			src:  `new String("😀😀").valueOf()`,
			want: "😀😀",
		},
		{
			name: "named key",
			src:  `Object.keys({"ab\0": 1})[0]`,
			want: "ab\x00",
		},
		{
			name: "cached index key",
			src:  `Object.keys({123: 1}); Object.keys({123: 2})[0]`,
			want: "123",
		},
		{
			name: "typeof",
			src:  `typeof 1`,
			want: "number",
		},
		{
			name: "above byte limit",
			src:  `"日日日"`,
			want: "日日日",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := runScript(cx, tc.name, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Errorf("String() = %q, want %q", got, tc.want)
			}
			if !heap.IsStrictlyEqual(nil, v, cx.NewString(tc.want)) {
				t.Error("value differs from NewString")
			}
		})
	}
}

func TestInternedStringValue(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	const text = "\xed\xa0\xbdabc"
	v := cx.NewString(text)
	for _, tc := range []struct {
		name  string
		value heap.Value
	}{
		{
			name:  "interned",
			value: heap.ObjectValue(cx.Intern(text)),
		},
		{
			name:  "shared",
			value: cx.SharedString(text),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !heap.IsStrictlyEqual(nil, tc.value, v) {
				t.Error("interned value differs from NewString")
			}
		})
	}
}

func TestShortStringToNumber(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, tc := range []struct {
		text wtf8.String
		want float64
	}{
		{
			text: "99999999",
			want: 99999999,
		},
		{
			text: "00001234",
			want: 1234,
		},
		{
			text: "0",
			want: 0,
		},
		{
			text: "",
			want: 0,
		},
		{
			text: "-0",
			want: math.Copysign(0, -1),
		},
		{
			text: "12.5",
			want: 12.5,
		},
		{
			text: "1e3",
			want: 1000,
		},
		{
			text: " 12 ",
			want: 12,
		},
		{
			text: "0x2a",
			want: 42,
		},
		{
			text: "1234567x",
			want: math.NaN(),
		},
		{
			text: "1\x00",
			want: math.NaN(),
		},
		{
			text: "１２",
			want: math.NaN(),
		},
		{
			text: "123456789",
			want: 123456789,
		},
	} {
		t.Run(string(tc.text), func(t *testing.T) {
			for _, value := range []heap.Value{cx.NewString(tc.text), heap.ObjectValue(cx.Intern(tc.text))} {
				got := cx.ToNumber(value)
				if math.IsNaN(tc.want) {
					if !math.IsNaN(got) {
						t.Errorf("ToNumber(%q) = %v, want NaN", tc.text, got)
					}
				} else if math.Float64bits(got) != math.Float64bits(tc.want) {
					t.Errorf("ToNumber(%q) = %v, want %v", tc.text, got, tc.want)
				}
			}
		})
	}
}

func BenchmarkShortStringProtoStart(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	v := cx.NewString("hello")
	key := cx.Intern("missingProp")
	b.Run("NamedProp", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = cx.GetV(v, key)
		}
	})
	b.Run("OutOfBoundsIndex", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = cx.Index(v, 10)
		}
	})
}

func TestShortStringProtoStart(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	sp := cx.Intrinsic(heap.IntrinsicStringPrototype)
	customKey := cx.Intern("customProp")
	cx.CreateDataPropertyOrThrow(sp, heap.NamedKey(customKey), heap.Number(42))
	cx.CreateDataPropertyOrThrow(sp, heap.IndexKey(10), heap.Number(99))

	v := cx.NewString("hello")
	if got := cx.GetV(v, customKey); got.Number() != 42 {
		t.Errorf("GetV(customProp) = %v, want 42", got)
	}
	if got := cx.GetV(v, cx.Key(heap.KeyLength)); got.Number() != 5 {
		t.Errorf("GetV(length) = %v, want 5", got)
	}
	if got := cx.Index(v, 1); got.String() != "e" {
		t.Errorf("Index(1) = %q, want \"e\"", got.String())
	}
	if got := cx.Index(v, 10); got.Number() != 99 {
		t.Errorf("Index(10) = %v, want 99", got)
	}
}

func TestLargeStringConstruction(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	text := wtf8.String(strings.Repeat("a", heap.PollChunk) + "😀")
	p := engine.PollerOf(cx)
	heap.PollerStartPollWatchdog(p, 0, nil)
	v := cx.NewStringBacked(text, len(text)+1)
	count, _ := heap.PollerStopPollWatchdog(p)
	if count == 0 {
		t.Error("large string construction did not poll")
	}
	if v.IsASCII() || v.StringLength() != heap.PollChunk+2 {
		t.Errorf("ASCII = %t, length = %d", v.IsASCII(), v.StringLength())
	}
}
