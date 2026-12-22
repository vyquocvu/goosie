// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package list_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/list"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestListFormatInvariants(t *testing.T) {
	locales := []locale.CLDR{"es", "en", "he", "ar", "ja", "fr", "de", "hi", "ru"}
	types := []string{"conjunction", "disjunction", "unit"}
	styles := []string{"long", "short", "narrow"}

	loneHigh := wtf8.FromUTF16([]uint16{0xD800})
	loneLow := wtf8.FromUTF16([]uint16{0xDC00})
	loneMixed := wtf8.FromUTF16([]uint16{'{', '0', '}', 0xD800})

	poisonPool := []wtf8.String{
		"",
		"{0}",
		"{1}",
		"{",
		"}",
		"'",
		"{" + "{0}",
		"{0} {1}",
		"a",
		"i",
		"o",
		"u",
		"hi",
		loneHigh,
		loneLow,
		loneMixed,
	}

	lists := [][]wtf8.String{
		{},
		{""},
		{"{0}"},
		{"{"},
		{"{" + "{0}"},
		{loneHigh},
		{"{0}", "{1}"},
		{"{", "}"},
		{"'", "{" + "{0}"},
		{"a", "i"},
		{"a", "o"},
		{"{0}", "{1}", "{" + "{0}"},
		{"", "{", "'", loneHigh, loneLow},
	}

	// Add length-20 list cycling through the poison pool.
	longList := make([]wtf8.String, 20)
	for i := range longList {
		longList[i] = poisonPool[i%len(poisonPool)]
	}
	lists = append(lists, longList)

	for _, loc := range locales {
		for _, typ := range types {
			for _, style := range styles {
				fm := list.NewFormatter(loc, typ, style)
				for idx, items := range lists {
					parts := fm.Format(nil, items)
					if len(items) == 0 {
						if len(parts) != 0 {
							t.Errorf("%s/%s/%s (empty): got %+v, want empty", loc, typ, style, parts)
						}
						continue
					}

					var elems []wtf8.String
					var joined wtf8.Builder
					for _, p := range parts {
						if p.Type != "element" && p.Type != "literal" {
							t.Errorf("%s/%s/%s (case %d): invalid part type %q", loc, typ, style, idx, p.Type)
						}
						if p.Type == "element" {
							if p.Index < 0 || p.Index >= len(items) || p.Value != items[p.Index] {
								t.Errorf("%s/%s/%s (case %d): invalid element part index %d for value %q", loc, typ, style, idx, p.Index, p.Value)
							}
							elems = append(elems, p.Value)
						} else if p.Index != -1 {
							t.Errorf("%s/%s/%s (case %d): literal part index = %d, want -1", loc, typ, style, idx, p.Index)
						}
						joined.WriteString(p.Value)
					}

					if len(elems) != len(items) {
						t.Errorf("%s/%s/%s (case %d): got %d element parts, want %d (parts=%+v)",
							loc, typ, style, idx, len(elems), len(items), parts)
						continue
					}
					for i := range items {
						if elems[i] != items[i] {
							t.Errorf("%s/%s/%s (case %d): element[%d]=%q, want %q",
								loc, typ, style, idx, i, elems[i], items[i])
						}
					}

					// Every literal '{' in input items must be preserved in the formatted output.
					inBraces := 0
					for _, item := range items {
						inBraces += strings.Count(string(item), "{")
					}
					if gotBraces := strings.Count(string(joined.String()), "{"); gotBraces < inBraces {
						t.Errorf("%s/%s/%s (case %d): literal '{' lost: got %d in %q, want >= %d",
							loc, typ, style, idx, gotBraces, joined.String(), inBraces)
					}
				}
			}
		}
	}

	// Explicit check for varying lengths 0, 1, 2, 3, 5, 20.
	for _, n := range []int{0, 1, 2, 3, 5, 20} {
		items := make([]wtf8.String, n)
		for i := range n {
			items[i] = wtf8.String(fmt.Sprintf("{%d}", i))
		}
		fm := list.NewFormatter("es", "conjunction", "long")
		parts := fm.Format(nil, items)
		var elemCount int
		for _, p := range parts {
			if p.Type == "element" {
				if p.Value != items[elemCount] {
					t.Errorf("es/n=%d: element[%d]=%q, want %q", n, elemCount, p.Value, items[elemCount])
				}
				elemCount++
			}
		}
		if elemCount != n {
			t.Errorf("es/n=%d: got %d elements, want %d", n, elemCount, n)
		}
	}
}
