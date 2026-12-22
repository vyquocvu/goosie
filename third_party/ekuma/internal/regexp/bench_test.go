// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// BenchmarkMatch measures typical patterns of game scripts on short strings:
// escape sequences in messages, note tags, trimming and a match that fails.
func BenchmarkMatch(b *testing.B) {
	cases := []struct {
		name    string
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
	}{
		{name: "escape", pattern: `\\V\[(\d+)\]`, flags: "gi", input: `Gold: \V[12] / \V[7] pieces`},
		{name: "notetag", pattern: `<(\w+):\s*(\d+)>`, flags: "", input: "<Price: 120>\n<Weight: 3>"},
		{name: "trim", pattern: `^\s+|\s+$`, flags: "g", input: "   some text with spaces   "},
		{name: "nomatch", pattern: `[\x1b\x1c]`, flags: "", input: "a message without any control code"},
		{name: "nonascii", pattern: `「(.+?)」`, flags: "", input: "勇者は言った。「こんにちは」と。"},
	}
	for _, c := range cases {
		f, err := regexp.ParseFlags(c.flags)
		if err != nil {
			b.Fatal(err)
		}
		re, err := regexp.Compile(nil, c.pattern, f)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(c.name, func(b *testing.B) {
			var m regexp.Matcher
			b.ReportAllocs()
			for b.Loop() {
				// Find every match, as a global replace does.
				for start := 0; start <= len(c.input); {
					caps, err := re.Match(nil, &m, c.input, start)
					if err != nil {
						b.Fatal(err)
					}
					if caps == nil {
						break
					}
					start = max(caps[1], caps[0]+1)
				}
			}
		})
	}
}

// BenchmarkIndexFoldASCIIAdversarial measures case-insensitive ASCII literal search on a
// repetitive input that triggers the linear-time fallback.
func BenchmarkIndexFoldASCIIAdversarial(b *testing.B) {
	pattern := wtf8.String(strings.Repeat("q", 50000) + "a")
	input := wtf8.String(strings.Repeat("q", 100000))
	re, err := regexp.Compile(nil, pattern, regexp.FlagIgnoreCase)
	if err != nil {
		b.Fatal(err)
	}
	var m regexp.Matcher
	b.ReportAllocs()
	for b.Loop() {
		if caps, err := re.Match(nil, &m, input, 0); err != nil {
			b.Fatal(err)
		} else if caps != nil {
			b.Fatalf("unexpected match: %v", caps)
		}
	}
}

// BenchmarkCompileRGI_Emoji measures repeated compilation of /\p{RGI_Emoji}/v.
func BenchmarkCompileRGI_Emoji(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := regexp.Compile(nil, `\p{RGI_Emoji}`, regexp.FlagUnicodeSets); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSkipLongAndNoASCIIStart(t *testing.T) {
	const longLen = (1 << 18) + 1024
	pad := strings.Repeat("a", longLen)
	cases := []struct {
		name    string
		pattern wtf8.String
		flags   regexp.Flags
		input   wtf8.String
		want    []int
	}{
		{
			name:    "1-byte ASCII start in long subject match",
			pattern: `z\d`,
			input:   wtf8.String(pad + "z7"),
			want:    []int{longLen, longLen + 2},
		},
		{
			name:    "1-byte ASCII start in long subject nomatch",
			pattern: `z\d`,
			input:   wtf8.String(pad),
			want:    nil,
		},
		{
			name:    "2-byte ASCII start in long subject match",
			pattern: `[xy]\d`,
			input:   wtf8.String(pad + "y9"),
			want:    []int{longLen, longLen + 2},
		},
		{
			name:    "2-byte ASCII start in long subject nomatch",
			pattern: `[xy]\d`,
			input:   wtf8.String(pad),
			want:    nil,
		},
		{
			name:    "no ASCII start on long ASCII subject",
			pattern: `[\u0100-\uFFFF]\d`,
			input:   wtf8.String(pad),
			want:    nil,
		},
		{
			name:    "no ASCII start on empty subject",
			pattern: `[\u0100-\uFFFF]`,
			input:   "",
			want:    nil,
		},
		{
			name:    "no ASCII start still matches non-ASCII",
			pattern: `[\u0100-\uFFFF]\d`,
			input:   wtf8.String("abcĀ5def"),
			want:    []int{3, 5},
		},
	}
	var m regexp.Matcher
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			re, err := regexp.Compile(nil, tc.pattern, tc.flags)
			if err != nil {
				t.Fatal(err)
			}
			got, err := re.Match(nil, &m, tc.input, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func BenchmarkSkipLongASCII(b *testing.B) {
	input := wtf8.String(strings.Repeat("a", (1<<19)+512))
	for _, tc := range []struct {
		name    string
		pattern wtf8.String
	}{
		{"1byte", `z\d`},
		{"2byte", `[xy]\d`},
		{"noASCII", `[\u0100-\uFFFF]\d`},
	} {
		re, err := regexp.Compile(nil, tc.pattern, 0)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(tc.name, func(b *testing.B) {
			var m regexp.Matcher
			b.ReportAllocs()
			for b.Loop() {
				if caps, err := re.Match(nil, &m, input, 0); err != nil {
					b.Fatal(err)
				} else if caps != nil {
					b.Fatalf("unexpected match: %v", caps)
				}
			}
		})
	}
}

func BenchmarkCompileUnicodePropertyClass(b *testing.B) {
	for _, pat := range []wtf8.String{`\p{L}`, `\p{Assigned}`} {
		b.Run(string(pat), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := regexp.Compile(nil, pat, regexp.FlagUnicode); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompileComplementedCaseFold(b *testing.B) {
	for _, tc := range []struct {
		name    string
		pattern wtf8.String
		flags   regexp.Flags
	}{
		{name: "atom_iu", pattern: `\D\S\W`, flags: regexp.FlagIgnoreCase | regexp.FlagUnicode},
		{name: "class_vi", pattern: `[\D\S\W]`, flags: regexp.FlagIgnoreCase | regexp.FlagUnicodeSets},
		{name: "prop_vi", pattern: `\P{Ll}`, flags: regexp.FlagIgnoreCase | regexp.FlagUnicodeSets},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := regexp.Compile(nil, tc.pattern, tc.flags); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
