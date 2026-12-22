// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package list

import (
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestChangesToEAndU(t *testing.T) {
	eCases := []struct {
		in   wtf8.String
		want bool
	}{
		{"", false},
		{"i", true},
		{"I", true},
		{"Iglesia", true},
		{"hi", true},
		{"HI", true},
		{"hijo", true},
		{"HIJO", true},
		{"hia", false},
		{"HIA", false},
		{"hie", false},
		{"HiElo", false},
		{"hola", false},
		{"a", false},
	}
	for _, tc := range eCases {
		if got := changesToE(tc.in); got != tc.want {
			t.Errorf("changesToE(%q) = %t, want %t", tc.in, got, tc.want)
		}
	}
	uCases := []struct {
		in   wtf8.String
		want bool
	}{
		{"", false},
		{"o", true},
		{"O", true},
		{"Oso", true},
		{"ho", true},
		{"HO", true},
		{"Hora", true},
		{"8", true},
		{"80", true},
		{"11", true},
		{"11 cosas", true},
		{"110", false},
		{"1", false},
		{"hola", true},
		{"hijo", false},
	}
	for _, tc := range uCases {
		if got := changesToU(tc.in); got != tc.want {
			t.Errorf("changesToU(%q) = %t, want %t", tc.in, got, tc.want)
		}
	}
}

func TestFormatNestedEquivalence(t *testing.T) {
	refNested := func(f *Formatter, list []wtf8.String) []Part {
		pattern := func(i int) string {
			switch {
			case i == 0:
				return f.start
			case i < len(list)-2:
				return f.middle
			}
			return f.end
		}
		parts := []Part{
			{
				Type:  "element",
				Value: list[len(list)-1],
				Index: len(list) - 1,
			},
		}
		for i := len(list) - 2; i >= 0; i-- {
			parts = deconstruct(pattern(i), []Part{
				{
					Type:  "element",
					Value: list[i],
					Index: i,
				},
			}, parts)
		}
		return parts
	}
	cases := []struct {
		name               string
		start, middle, end string
	}{
		{"reversed", "{1}, {0}", "{1}; {0}", "{1} & {0}"},
		{"wrapped", "({0}:{1})", "[{0}|{1}]", "<{0}/{1}>"},
		{"dup0", "{0}+{0},{1}", "{0},{1}", "{0}&{1}"},
		{"no1_in_middle", "({1})", "{0}!", "{0}-{1}"},
		{"multi1", "{1}/{0}/{1}", "{0},{1}", "{0}&{1}"},
		{"literal_brace", "{a} {0}, {1}", "{b} {0}, {1}", "{c} {0} & {1}"},
		{"double_brace", "{{0}}, {1}", "{{0}}, {{1}}", "{{0}} & {{1}}"},
		{"literal_brace_reversed", "{x} {1}, {0}", "{y} {1}; {0}", "{z} {1} & {0}"},
		{"literal_brace_multi1", "{x} {1}/{0}/{1}", "{0},{1}", "{0}&{1}"},
		{"literal_brace_no1", "{x} {1}", "{y} {0}!", "{0}-{1}"},
	}
	in := []wtf8.String{"a", "b", "c", "d", "e"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &Formatter{
				start:       tc.start,
				middle:      tc.middle,
				end:         tc.end,
				startSplit:  makeSplitPattern(tc.start),
				middleSplit: makeSplitPattern(tc.middle),
				endSplit:    makeSplitPattern(tc.end),
			}
			got := f.Format(nil, in)
			want := refNested(f, in)
			if !slices.Equal(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}

func TestLiteralBracePatterns(t *testing.T) {
	lit := func(v wtf8.String) Part {
		return Part{
			Type:  "literal",
			Value: v,
			Index: -1,
		}
	}
	elem := func(v wtf8.String, idx int) Part {
		return Part{
			Type:  "element",
			Value: v,
			Index: idx,
		}
	}

	t.Run("deconstruct", func(t *testing.T) {
		cases := []struct {
			name    string
			pattern string
			want    []Part
		}{
			{
				name:    "unknown_placeable_before_0_and_1",
				pattern: "{foo} {0} {bar} {1} {baz}",
				want:    []Part{lit("{foo} "), elem("a", 0), lit(" {bar} "), elem("b", 1), lit(" {baz}")},
			},
			{
				name:    "adjacent_open_braces",
				pattern: "{{0}} and {{1}}",
				want:    []Part{lit("{"), elem("a", 0), lit("} and {"), elem("b", 1), lit("}")},
			},
			{
				name:    "incomplete_0_before_1",
				pattern: "{0{1}",
				want:    []Part{lit("{0"), elem("b", 1)},
			},
			{
				name:    "trailing_unclosed_brace",
				pattern: "{0} {x",
				want:    []Part{elem("a", 0), lit(" {x")},
			},
			{
				name:    "only_literal_brace",
				pattern: "{",
				want:    []Part{lit("{")},
			},
			{
				name:    "reversed_after_literal_brace",
				pattern: "{2} {1} before {0}",
				want:    []Part{lit("{2} "), elem("b", 1), lit(" before "), elem("a", 0)},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := &Formatter{
					pair:      tc.pattern,
					pairSplit: makeSplitPattern(tc.pattern),
				}
				got := f.Format(nil, []wtf8.String{"a", "b"})
				if !slices.Equal(got, tc.want) {
					t.Errorf("Format(%q) = %v, want %v", tc.pattern, got, tc.want)
				}
			})
		}
	})

	t.Run("nested", func(t *testing.T) {
		cases := []struct {
			name               string
			start, middle, end string
			in                 []wtf8.String
			want               []Part
		}{
			{
				name:   "literal_brace_before_0_and_1",
				start:  "{s} {0}, {1}",
				middle: "{m} {0}, {1}",
				end:    "{e} {0} {x} {1} {t}",
				in:     []wtf8.String{"a", "b", "c", "d"},
				want: []Part{
					lit("{s} "), elem("a", 0), lit(", "),
					lit("{m} "), elem("b", 1), lit(", "),
					lit("{e} "), elem("c", 2), lit(" {x} "), elem("d", 3), lit(" {t}"),
				},
			},
			{
				name:   "double_brace_around_placeables",
				start:  "{{0}}, {{1}}",
				middle: "{{0}}, {{1}}",
				end:    "{{0}} & {{1}}",
				in:     []wtf8.String{"a", "b", "c"},
				want: []Part{
					lit("{"), elem("a", 0), lit("}, {"),
					lit("{"), elem("b", 1), lit("} & {"),
					elem("c", 2),
					lit("}"),
					lit("}"),
				},
			},
			{
				name:   "literal_brace_in_after_section",
				start:  "{a} {1} {b} {0} {c}",
				middle: "{0}, {1}",
				end:    "{d} {0} & {1}",
				in:     []wtf8.String{"x", "y", "z"},
				want: []Part{
					lit("{a} "),
					lit("{d} "), elem("y", 1), lit(" & "), elem("z", 2),
					lit(" {b} "), elem("x", 0), lit(" {c}"),
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := &Formatter{
					start:       tc.start,
					middle:      tc.middle,
					end:         tc.end,
					startSplit:  makeSplitPattern(tc.start),
					middleSplit: makeSplitPattern(tc.middle),
					endSplit:    makeSplitPattern(tc.end),
				}
				got := f.Format(nil, tc.in)
				if !slices.Equal(got, tc.want) {
					t.Errorf("Format(%q) =\n got  %v\n want %v", tc.in, got, tc.want)
				}
			})
		}
	})
}

func TestFormatNestedLimitedStrictBounds(t *testing.T) {
	in := []wtf8.String{"a", "b", "c", "d"}
	for _, tc := range []struct {
		name               string
		start, middle, end string
	}{
		{
			name:   "reversed",
			start:  "{1}, {0}",
			middle: "{1}; {0}",
			end:    "{1} & {0}",
		},
		{
			name:   "multi1",
			start:  "{1}/{0}/{1}",
			middle: "{0},{1}",
			end:    "{0}&{1}",
		},
	} {
		f := &Formatter{
			start:       tc.start,
			middle:      tc.middle,
			end:         tc.end,
			startSplit:  makeSplitPattern(tc.start),
			middleSplit: makeSplitPattern(tc.middle),
			endSplit:    makeSplitPattern(tc.end),
		}
		for _, maxParts := range []int{-1, 0} {
			if parts, ok := f.FormatLimited(nil, in, maxParts); ok || parts != nil {
				t.Errorf("%s: FormatLimited(maxParts=%d) = (%d parts, %v), want (nil, false)", tc.name, maxParts, len(parts), ok)
			}
		}
		want := f.Format(nil, in)
		if parts, ok := f.FormatLimited(nil, in, len(want)); !ok || !slices.Equal(parts, want) {
			t.Errorf("%s: FormatLimited(exact=%d) = (%d parts, %v), want (%d, true)", tc.name, len(want), len(parts), ok, len(want))
		}
		if parts, ok := f.FormatLimited(nil, in, len(want)-1); ok || parts != nil {
			t.Errorf("%s: FormatLimited(len-1=%d) = (%d parts, %v), want (nil, false)", tc.name, len(want)-1, len(parts), ok)
		}
	}
}
