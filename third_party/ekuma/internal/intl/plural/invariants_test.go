// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package plural_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
)

func TestPluralInvariants(t *testing.T) {
	locales := []locale.CLDR{
		"en", "fr", "es", "ar", "de", "ja", "pl", "ru", "sl", "sr",
		"hi", "cy", "pt-BR", "pt-PT", "zh", "he", "und",
	}
	validCat := map[string]bool{
		"zero":  true,
		"one":   true,
		"two":   true,
		"few":   true,
		"many":  true,
		"other": true,
	}

	numericStrings := []string{
		"0", "0.0", "1", "1.0", "1.5", "2", "3", "4", "5", "11", "12",
		"21", "22", "23", "100", "101", "1000", "1000000",
		"1" + strings.Repeat("0", 20),
		"1" + strings.Repeat("0", 25),
		"1" + strings.Repeat("0", 500),
		strings.Repeat("9", 200) + ".5",
	}
	exponents := []int{-100, -6, -1, 0, 3, 6, 9, 20, 25, 308, 100000}

	for _, loc := range locales {
		for _, ordinal := range []bool{false, true} {
			cats := plural.Categories(loc, ordinal)
			if len(cats) == 0 {
				t.Fatalf("%s(ordinal=%v): empty Categories", loc, ordinal)
			}
			seen := make(map[string]bool, len(cats))
			for _, c := range cats {
				if !validCat[c] {
					t.Errorf("%s(ordinal=%v): invalid category %q", loc, ordinal, c)
				}
				if seen[c] {
					t.Errorf("%s(ordinal=%v): duplicate category %q", loc, ordinal, c)
				}
				seen[c] = true
			}
			if !seen["other"] {
				t.Errorf("%s(ordinal=%v): Categories %v missing \"other\"", loc, ordinal, cats)
			}

			for _, s := range numericStrings {
				for _, e := range exponents {
					got := plural.Select(nil, loc, ordinal, s, e)
					if !slices.Contains(cats, got) {
						t.Errorf("%s(ordinal=%v) Select(%q, %d) = %q, not in Categories %v", loc, ordinal, s, e, got, cats)
					}
				}
			}

			// Boundary / malformed strings must never panic and must return a valid category.
			for _, bad := range []string{"", "-0", "-1", "NaN", "Infinity", "-Infinity"} {
				got := plural.Select(nil, loc, ordinal, bad, 0)
				if !validCat[got] {
					t.Errorf("%s(ordinal=%v) Select(%q, 0) = %q, not a valid category", loc, ordinal, bad, got)
				}
			}
		}

		// SelectRange across all pairs of cardinal categories.
		cardinalCats := plural.Categories(loc, false)
		for _, start := range cardinalCats {
			for _, end := range cardinalCats {
				got := plural.SelectRange(loc, start, end)
				if !slices.Contains(cardinalCats, got) {
					t.Errorf("%s SelectRange(%q, %q) = %q, not in Categories %v", loc, start, end, got, cardinalCats)
				}
			}
		}
		// Malformed categories in SelectRange must not panic.
		for _, bad := range []string{"", "unknown"} {
			_ = plural.SelectRange(loc, bad, "other")
			_ = plural.SelectRange(loc, "other", bad)
		}
	}
}
