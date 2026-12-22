// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package list_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/list"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestListFormatElementPreservation(t *testing.T) {
	locales := []locale.CLDR{"en-US", "es-ES", "he-IL", "ja-JP", "ar-EG", "ur-PK", "de-DE"}
	types := []string{"conjunction", "disjunction", "unit"}
	styles := []string{"long", "short", "narrow"}
	inputs := [][]wtf8.String{
		{},
		{""},
		{"a"},
		{"a", "b"},
		{"a", "i", "hi", "hia", "o", "ho", "8", "11", "שלום", "abc"},
	}

	for _, l := range locales {
		for _, typ := range types {
			for _, style := range styles {
				fm := list.NewFormatter(l, typ, style)
				for _, in := range inputs {
					parts := fm.Format(nil, in)
					var elems []wtf8.String
					for _, p := range parts {
						if p.Type != "element" && p.Type != "literal" {
							t.Errorf("%s/%s/%s: unexpected part type %q", l, typ, style, p.Type)
						}
						if p.Type == "element" {
							elems = append(elems, p.Value)
						}
					}
					if !slices.Equal(elems, in) {
						t.Errorf("%s/%s/%s (%q): elements=%q, want %q", l, typ, style, in, elems, in)
					}
				}
			}
		}
	}
}

func TestListFormatHebrewLoneSurrogate(t *testing.T) {
	fm := list.NewFormatter("he", "conjunction", "long")
	loneHigh := wtf8.FromUTF16([]uint16{0xD800})
	parts := fm.Format(nil, []wtf8.String{"א", loneHigh})
	want := []list.Part{
		{
			Type:  "element",
			Value: "א",
			Index: 0,
		},
		{
			Type:  "literal",
			Value: " ו-",
			Index: -1,
		},
		{
			Type:  "element",
			Value: loneHigh,
			Index: 1,
		},
	}
	if !slices.Equal(parts, want) {
		t.Errorf("got %+v, want %+v", parts, want)
	}
}

func TestFormatPollsDuringListGrowth(t *testing.T) {
	fm := list.NewFormatter("en", "conjunction", "long")
	var polled bool
	fm.Format(poll.Func(func() { polled = true }), make([]wtf8.String, 10000))
	if !polled {
		t.Error("formatting 10000 elements did not poll")
	}
}

func TestFormatLimited(t *testing.T) {
	fm := list.NewFormatter("en-US", "conjunction", "long")
	in := []wtf8.String{"a", "b", "c", "d"}
	// "a, b, c, and d" produces 7 parts.
	if parts, ok := fm.FormatLimited(nil, in, 7); !ok || len(parts) != 7 {
		t.Errorf("FormatLimited(maxParts=7) = (%d parts, %v), want (7, true)", len(parts), ok)
	}
	if parts, ok := fm.FormatLimited(nil, in, 6); ok || parts != nil {
		t.Errorf("FormatLimited(maxParts=6) = (%d parts, %v), want (nil, false)", len(parts), ok)
	}

	// Negative maxParts rejects every input, including empty.
	for _, listIn := range [][]wtf8.String{
		{},
		{"a"},
		{"a", "b"},
		{"a", "b", "c", "d"},
	} {
		if parts, ok := fm.FormatLimited(nil, listIn, -1); ok || parts != nil {
			t.Errorf("FormatLimited(len=%d, maxParts=-1) = (%d parts, %v), want (nil, false)", len(listIn), len(parts), ok)
		}
	}

	// Zero maxParts accepts only an empty list and rejects non-empty lists in O(1).
	if parts, ok := fm.FormatLimited(nil, nil, 0); !ok || len(parts) != 0 {
		t.Errorf("FormatLimited(empty, maxParts=0) = (%d parts, %v), want (0, true)", len(parts), ok)
	}
	for _, listIn := range [][]wtf8.String{
		{"a"},
		{"a", "b"},
		{"a", "b", "c", "d"},
	} {
		if parts, ok := fm.FormatLimited(nil, listIn, 0); ok || parts != nil {
			t.Errorf("FormatLimited(len=%d, maxParts=0) = (%d parts, %v), want (nil, false)", len(listIn), len(parts), ok)
		}
	}
}

func BenchmarkListFormat(b *testing.B) {
	b.Run("English", func(b *testing.B) {
		fm := list.NewFormatter("en-US", "conjunction", "long")
		in := []wtf8.String{"apples", "bananas", "cherries", "dates", "elderberries"}
		b.ReportAllocs()
		for b.Loop() {
			_ = fm.Format(nil, in)
		}
	})
	b.Run("SpanishLongElement", func(b *testing.B) {
		fm := list.NewFormatter("es-ES", "conjunction", "long")
		longItem := wtf8.String("I" + strings.Repeat("abcdefghij", 100))
		in := []wtf8.String{"uno", "dos", longItem}
		b.ReportAllocs()
		for b.Loop() {
			_ = fm.Format(nil, in)
		}
	})
	b.Run("LargeList", func(b *testing.B) {
		fm := list.NewFormatter("en-US", "conjunction", "long")
		in := make([]wtf8.String, 100)
		for i := range in {
			in[i] = "item"
		}
		b.ReportAllocs()
		for b.Loop() {
			_ = fm.Format(nil, in)
		}
	})
}
