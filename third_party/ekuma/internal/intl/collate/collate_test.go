// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collate_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/collate"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestSort(t *testing.T) {
	tertiary := collate.Options{
		Strength: 3,
	}
	for _, tc := range []struct {
		name   string
		locale locale.CLDR
		typ    string
		opts   collate.Options
		in     string
		want   string
	}{
		{
			name:   "root",
			locale: "und",
			typ:    "standard",
			opts:   tertiary,
			in:     "b B a A á ä ab",
			want:   "a A á ä ab b B",
		},
		{
			name:   "contraction of a tailoring",
			locale: "cs",
			typ:    "standard",
			opts:   tertiary,
			in:     "i h ch c č",
			want:   "c č h ch i",
		},
		{
			name:   "expansion of a tailoring",
			locale: "de",
			typ:    "phonebk",
			opts:   tertiary,
			in:     "Af Ab Ä",
			want:   "Ab Ä Af",
		},
		{
			name:   "search",
			locale: "de",
			typ:    "search",
			opts:   tertiary,
			in:     "Ä AE",
			want:   "AE Ä",
		},
		{
			name:   "primary after z",
			locale: "sv",
			typ:    "standard",
			opts:   tertiary,
			in:     "ö z ä a o",
			want:   "a o z ä ö",
		},
		{
			name:   "reordering",
			locale: "ru",
			typ:    "standard",
			opts:   tertiary,
			in:     "b б a а",
			want:   "а б a b",
		},
		{
			name:   "default type with an inherited tailoring",
			locale: "zh-Hant",
			typ:    "standard",
			opts:   tertiary,
			in:     "国 中 人 a",
			want:   "人 中 国 a",
		},
		{
			name:   "pinyin",
			locale: "zh",
			typ:    "standard",
			opts:   tertiary,
			in:     "中 人 北 国",
			want:   "北 国 人 中",
		},
		{
			name:   "case first of a tailoring",
			locale: "da",
			typ:    "standard",
			opts: collate.Options{
				Strength:  3,
				CaseFirst: "upper",
			},
			in:   "a A b B",
			want: "A a B b",
		},
		{
			name:   "numeric",
			locale: "und",
			typ:    "standard",
			opts: collate.Options{
				Strength: 3,
				Numeric:  true,
			},
			in:   "a10 a2 a01 a1x",
			want: "a01 a1x a2 a10",
		},
		{
			name:   "prefix",
			locale: "ja",
			typ:    "standard",
			opts:   tertiary,
			in:     "カー カア",
			want:   "カー カア",
		},
	} {
		c := collate.New(tc.locale, tc.typ, tc.opts)
		got := strings.Fields(tc.in)
		slices.SortStableFunc(got, func(a, b string) int {
			return c.Compare(nil, wtf8.String(a), wtf8.String(b))
		})
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, s, tc.want)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts collate.Options
		a, b wtf8.String
		want int
	}{
		{
			name: "canonical equivalence",
			opts: collate.Options{
				Strength: 3,
			},
			a:    "ạ̈",
			b:    "ạ̈",
			want: 0,
		},
		{
			name: "base",
			opts: collate.Options{
				Strength: 1,
			},
			a:    "á",
			b:    "A",
			want: 0,
		},
		{
			name: "accent",
			opts: collate.Options{
				Strength: 2,
			},
			a:    "á",
			b:    "a",
			want: 1,
		},
		{
			name: "case level",
			opts: collate.Options{
				Strength:  1,
				CaseLevel: true,
			},
			a:    "a",
			b:    "á",
			want: 0,
		},
		{
			name: "case level with cases",
			opts: collate.Options{
				Strength:  1,
				CaseLevel: true,
			},
			a:    "a",
			b:    "A",
			want: -1,
		},
		{
			name: "punctuation ignored",
			opts: collate.Options{
				Strength:          3,
				IgnorePunctuation: true,
			},
			a:    "a-b",
			b:    "ab",
			want: 0,
		},
		{
			name: "punctuation",
			opts: collate.Options{
				Strength: 3,
			},
			a:    "a-b",
			b:    "ab",
			want: -1,
		},
	} {
		c := collate.New("und", "standard", tc.opts)
		if got := c.Compare(nil, tc.a, tc.b); got != tc.want {
			t.Errorf("%s: Compare(%q, %q): got %d, want %d", tc.name, tc.a, tc.b, got, tc.want)
		}
	}
}

func TestNumericSegmentLeadingZeros(t *testing.T) {
	c := collate.New("en", "standard", collate.Options{
		Strength: 3,
		Numeric:  true,
	})
	segment := wtf8.String(strings.Repeat("9", 254))
	if got := c.Compare(nil, "0"+segment+"001", segment+"1"); got != 0 {
		t.Errorf("leading zeros in successive numeric segments: got %d, want 0", got)
	}
}

func TestBackwardSecondary(t *testing.T) {
	// French of Canada compares the accents from the end of the strings.
	for _, tc := range []struct {
		locale locale.CLDR
		want   int
	}{
		{
			locale: "fr",
			want:   -1,
		},
		{
			locale: "fr-CA",
			want:   1,
		},
	} {
		c := collate.New(tc.locale, "standard", collate.Options{
			Strength: 3,
		})
		if got := c.Compare(nil, "coté", "côte"); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.locale, got, tc.want)
		}
	}
}

func TestDefaults(t *testing.T) {
	for _, tc := range []struct {
		locale            locale.CLDR
		caseFirst         string
		ignorePunctuation bool
	}{
		{
			locale:    "en",
			caseFirst: "false",
		},
		{
			locale:    "da",
			caseFirst: "upper",
		},
		{
			locale:            "th",
			caseFirst:         "false",
			ignorePunctuation: true,
		},
	} {
		cf, ip := collate.Defaults(tc.locale, "standard")
		if cf != tc.caseFirst || ip != tc.ignorePunctuation {
			t.Errorf("Defaults(%q): got %q, %t; want %q, %t", tc.locale, cf, ip, tc.caseFirst, tc.ignorePunctuation)
		}
	}
}

func TestDiscontiguousContractions(t *testing.T) {
	c := collate.New("und", "standard", collate.Options{
		Strength: 3,
	})
	// U+0438 + U+0306 is a root contraction; U+0323 (ccc=220) does not block U+0306 (ccc=230).
	if got := c.Compare(nil, "и\u0323\u0306", "й\u0323"); got != 0 {
		t.Errorf("discontiguous root contraction: got %d, want 0", got)
	}
	// U+0300 (ccc=230) blocks U+0306 (ccc=230) from contracting with U+0438.
	if got := c.Compare(nil, "и\u0300\u0306", "й\u0300"); got == 0 {
		t.Errorf("blocked combining mark unexpectedly contracted")
	}
	// Repeated discontiguous contractions in a longer string must not corrupt subsequent runes.
	a := wtf8.String(strings.Repeat("и\u0323\u0306", 2000) + "a")
	b := wtf8.String(strings.Repeat("й\u0323", 2000) + "b")
	if got := c.Compare(nil, a, b); got != -1 {
		t.Errorf("repeated discontiguous contractions: got %d, want -1", got)
	}
	// Multi-character contractions with intervening non-starter combining marks across strengths
	// and canonical equivalences.
	for _, strength := range []int{1, 2, 3} {
		// Root contraction with multiple non-blocking marks (ccc=220, ccc=216) before U+0306 (ccc=230).
		cr := collate.New("und", "standard", collate.Options{
			Strength: strength,
		})
		if got := cr.Compare(nil, "и\u031b\u0323\u0306", "й\u031b\u0323"); got != 0 {
			t.Errorf("strength=%d multi-mark discontiguous contraction: got %d, want 0", strength, got)
		}
		// Tailored Czech contraction "ch" sorts after "h" and before "i"; a combining mark on "c"
		// (ccc=230) must not prevent "c" from sorting before "h", while "ch" with trailing mark
		// still contracts and sorts after "h".
		cs := collate.New("cs", "standard", collate.Options{
			Strength: strength,
		})
		if got := cs.Compare(nil, "h", "ch\u0301"); got != -1 {
			t.Errorf("strength=%d cs contraction with trailing mark: got %d, want -1", strength, got)
		}
		if got := cs.Compare(nil, "ch\u0323\u0301", "ch\u0301\u0323"); got != 0 {
			t.Errorf("strength=%d cs contraction canonical mark reorder: got %d, want 0", strength, got)
		}
	}
}

func TestCommonPrefixCompare(t *testing.T) {
	c := collate.New("und", "standard", collate.Options{
		Strength: 3,
	})
	prefix := strings.Repeat("x", 1024)
	for _, tc := range []struct {
		name string
		a, b string
		want int
	}{
		{
			name: "ascii_diff",
			a:    prefix + "a",
			b:    prefix + "b",
			want: -1,
		},
		{
			name: "combining_mark_equal",
			a:    prefix + "e\u0301",
			b:    prefix + "\u00e9",
			want: 0,
		},
		{
			name: "combining_mark_after_shared_base",
			a:    prefix + "e\u0301",
			b:    prefix + "e",
			want: 1,
		},
		{
			name: "root_contraction_after_ascii",
			a:    prefix + "l\u00b7",
			b:    prefix + "l\u00b7",
			want: 0,
		},
	} {
		if got := c.Compare(nil, wtf8.String(tc.a), wtf8.String(tc.b)); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func BenchmarkCompare(b *testing.B) {
	var words []wtf8.String
	for w := range strings.FieldsSeq("The quick brown fox jumps over the lazy dog Ångström façade naïve coöperate résumé Zürich") {
		words = append(words, wtf8.String(w))
	}
	for _, l := range []locale.CLDR{"und", "de", "zh"} {
		b.Run(string(l), func(b *testing.B) {
			c := collate.New(l, "standard", collate.Options{
				Strength: 3,
			})
			for b.Loop() {
				s := slices.Clone(words)
				slices.SortFunc(s, func(a, b wtf8.String) int {
					return c.Compare(nil, a, b)
				})
			}
		})
	}
}

func BenchmarkCompareContractions(b *testing.B) {
	c := collate.New("und", "standard", collate.Options{
		Strength: 3,
	})
	// Root contractions: Cyrillic "и" + U+0306 (combining breve) = "й" in NFD.
	// Inserting U+0323 (ccc=220 < ccc=230) produces discontiguous root contractions.
	b.Run("RootContiguous", func(b *testing.B) {
		x := wtf8.String(strings.Repeat("и\u0306", 64) + "a")
		y := wtf8.String(strings.Repeat("и\u0306", 64) + "b")
		b.ReportAllocs()
		for b.Loop() {
			_ = c.Compare(nil, x, y)
		}
	})
	b.Run("RootDiscontiguous", func(b *testing.B) {
		x := wtf8.String(strings.Repeat("и\u0323\u0306", 64) + "a")
		y := wtf8.String(strings.Repeat("и\u0323\u0306", 64) + "b")
		b.ReportAllocs()
		for b.Loop() {
			_ = c.Compare(nil, x, y)
		}
	})
}

func TestTailoringCaseLevelRespectsStrength(t *testing.T) {
	// cu/standard sets [caseLevel on]; primary and secondary strengths without CaseLevel must
	// ignore case differences.
	for _, strength := range []int{1, 2} {
		c := collate.New("cu", "standard", collate.Options{Strength: strength})
		if got := c.Compare(nil, "a", "A"); got != 0 {
			t.Errorf("cu/standard strength %d: Compare(\"a\", \"A\") = %d, want 0", strength, got)
		}
	}
	c := collate.New("cu", "standard", collate.Options{Strength: 3})
	if got := c.Compare(nil, "a", "A"); got == 0 {
		t.Errorf("cu/standard strength 3: Compare(\"a\", \"A\") = 0, want nonzero")
	}
}

func TestDiscontiguousContractionPoll(t *testing.T) {
	c := collate.New("und", "standard", collate.Options{
		Strength: 3,
	})
	// U+0F71 (ccc=129) + U+0F72 (ccc=130) is a root contraction (same as U+0F73 in NFD).
	// A second U+0F71 (ccc=129) does not block U+0F72 (ccc=130 > 129).
	if got := c.Compare(nil, "\u0F71\u0F71\u0F72", "\u0F73\u0F71"); got != 0 {
		t.Errorf("discontiguous Tibetan contraction: got %d, want 0", got)
	}

	type stopSignal struct{}
	for _, tc := range []struct {
		name string
		a    wtf8.String
	}{
		{
			name: "repeated_0F71",
			a:    wtf8.String(strings.Repeat("\u0F71", 300_000)),
		},
		{
			name: "repeated_0F71_0F72",
			a:    wtf8.String(strings.Repeat("\u0F71", 100_000) + strings.Repeat("\u0F72", 100_000)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var polls int
			var stopped bool
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(stopSignal); ok {
							stopped = true
							return
						}
						panic(r)
					}
				}()
				c.Compare(poll.Func(func() {
					polls++
					if polls >= 50 {
						panic(stopSignal{})
					}
				}), tc.a, "a")
			}()
			if !stopped {
				t.Errorf("%s: Compare did not stop on poll (polls=%d)", tc.name, polls)
			}
		})
	}
}

func TestCompareZeroWeightAndLargePoll(t *testing.T) {
	c := collate.New("und", "standard", collate.Options{
		Strength:          3,
		IgnorePunctuation: true,
	})
	spaces := strings.Repeat(" ", 1<<18)
	a := wtf8.String(spaces + "a")
	b := wtf8.String(spaces + "b")

	var polls int
	if got := c.Compare(poll.Func(func() { polls++ }), a, b); got >= 0 {
		t.Errorf("Compare(spaces+a, spaces+b) = %d, want < 0", got)
	}
	if polls == 0 {
		t.Errorf("Compare(spaces+a, spaces+b) did not poll")
	}

	// Verify zero-weight skipping in compareLevel polls when comparing two strings with
	// millions of ignored spaces and a single non-ignored difference.
	type stopSignal struct{}
	var stopped bool
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stopSignal); ok {
					stopped = true
					return
				}
				panic(r)
			}
		}()
		c.Compare(poll.Func(func() {
			panic(stopSignal{})
		}), wtf8.String("a"+spaces), wtf8.String("b"+spaces))
	}()
	if !stopped {
		t.Errorf("Compare on large strings did not stop on poll")
	}
}

func TestBurmeseDiscontiguousThenContiguousContraction(t *testing.T) {
	c := collate.New("my", "standard", collate.Options{
		Strength: 3,
	})
	// In Burmese (my), U+1000+U+103A contracts discontiguously across U+1037 (ccc=7 < ccc=9),
	// leaving [U+1000, U+1037, -1, U+1038]. The -1 tombstone must be transparent so U+1037+U+1038
	// still matches its contiguous contraction.
	// Compare with the equivalent sequence where U+1000+U+103A is separated from U+1037+U+1038 by
	// nothing, versus a string with an intervening ignorable U+200B that breaks U+1037+U+1038:
	// with the contraction intact, "\u1000\u1037\u103A\u1038" must differ from "\u1000\u103A\u1037\u200B\u1038"
	// in the exact same direction as "\u1037\u1038" vs "\u1037\u200B\u1038".
	standalone := c.Compare(nil, "\u1037\u1038", "\u1037\u200B\u1038")
	if standalone == 0 {
		t.Fatal("expected U+1037+U+1038 contraction to differ from uncontracted U+1037 + U+1038")
	}
	got := c.Compare(nil, "\u1000\u1037\u103A\u1038", "\u1000\u103A\u1037\u200B\u1038")
	if got != standalone {
		t.Errorf("Compare(discontiguous+contiguous, broken) = %d, want %d", got, standalone)
	}
}

func TestDiscontiguousContractionLinear(t *testing.T) {
	// Repeated non-starters that begin contractions (U+0F71 ccc=129 in root/"en",
	// U+0307 ccc=230 in "lt") must not trigger quadratic discontiguous scans.
	en := collate.New("und", "standard", collate.Options{
		Strength: 3,
	})
	tibetan := wtf8.String(strings.Repeat("\u0F71", 20000))
	if got := en.Compare(nil, tibetan, tibetan); got != 0 {
		t.Errorf("en.Compare(20000x U+0F71) = %d, want 0", got)
	}

	lt := collate.New("lt", "standard", collate.Options{
		Strength: 3,
	})
	dot := wtf8.String(strings.Repeat("\u0307", 20000))
	if got := lt.Compare(nil, dot, dot); got != 0 {
		t.Errorf("lt.Compare(20000x U+0307) = %d, want 0", got)
	}

	// Repeated lower-CCC marks followed by matching higher-CCC marks exercise tombstone
	// advancement across CCC groups: 5000x U+0F71 + 5000x U+0F72 contracts pairwise into
	// 5000x (U+0F71+U+0F72), matching U+0F73 repeated 5000 times (NFD of U+0F73 is U+0F71+U+0F72).
	const n = 5000
	discontig := wtf8.String(strings.Repeat("\u0F71", n) + strings.Repeat("\u0F72", n))
	contig := wtf8.String(strings.Repeat("\u0F71\u0F72", n))
	if got := en.Compare(nil, discontig, contig); got != 0 {
		t.Errorf("en.Compare(discontiguous U+0F71/U+0F72, contiguous) = %d, want 0", got)
	}
}

func TestStreamingSortKeys(t *testing.T) {
	const pad = "0123456789xyz"
	zeros := strings.Repeat("٠", 600)
	digits := strings.Repeat("7", 254)
	marks := strings.Repeat("\u0323", 40)
	pairs := [][2]string{
		{"a" + pad, "b" + pad},
		{"côte\uFFFEcote", "cote\uFFFEcôté"},
		{"a\u0301b\u0300", "ab\u0301"},
		{"A" + marks + "b", "a" + marks + "B"},
		{"a" + marks + "b", "aB" + marks},
		{"-́\uFFFEa", "-\uFFFEA"},
		{"a-b", "ab"},
		{"xyzchad", "xyzciad"},
		{"dzsungel", "dzsüŋgel"},
		{"l·l", "ll"},
		{"o\u0308", "oe"},
		{"abи" + marks + "\u0306", "abй" + marks},
		{"a\u1000\u1037\u103A\u1038", "a\u1000\u103A\u1037\u200B\u1038"},
		{"x" + strings.Repeat("\u0F71", 46) + strings.Repeat("\u0F72", 46), "x" + strings.Repeat("\u0F73", 46)},
		{"\xed\xa0\x80𐀀", "𐀀\xed\xb0\x80"},
		{"0" + zeros + "2", "10"},
		{digits + zeros + "4", digits + "5"},
		{pad + "." + zeros, pad + ".0"},
		{"é", "e\u0301"},
	}
	for _, loc := range []locale.CLDR{"und", "cs", "fr-CA", "hu", "de", "my", "ca", "ru"} {
		typ := "standard"
		if loc == "de" {
			typ = "phonebk"
		}
		for bits := range 16 {
			for _, first := range []string{"false", "lower", "upper"} {
				for strength := 1; strength <= collate.StrengthIdentical; strength++ {
					opts := collate.Options{
						Strength:          strength,
						Backwards:         bits&1 != 0,
						CaseLevel:         bits&2 != 0,
						Numeric:           bits&4 != 0,
						IgnorePunctuation: bits&8 != 0,
						CaseFirst:         first,
					}
					c := collate.New(loc, typ, opts)
					for i, pair := range pairs {
						a, b := wtf8.String(pair[0]), wtf8.String(pair[1])
						want := bytes.Compare(c.SortKey(nil, a), c.SortKey(nil, b))
						size := 4 + (bits+i)%13
						if got := c.CompareChunks(a, b, size); got != want {
							t.Errorf("%s %+v pair %d chunk %d: got %d, want %d", loc, opts, i, size, got, want)
							return
						}
					}
				}
			}
		}
	}
}

func TestEarlyPrimaryDifference(t *testing.T) {
	tail := wtf8.String(strings.Repeat("x", 1<<20))
	for _, loc := range []locale.CLDR{"und", "cs", "fr-CA"} {
		c := collate.New(loc, "standard", collate.Options{
			Strength:          collate.StrengthIdentical,
			Backwards:         true,
			Numeric:           true,
			IgnorePunctuation: true,
			CaseLevel:         true,
		})
		var polls int
		if got := c.Compare(poll.Func(func() { polls++ }), "a"+tail, "b"+tail); got != -1 || polls > 2 {
			t.Errorf("%s: got %d with %d polls, want -1 without scanning the suffix", loc, got, polls)
		}
	}
}
