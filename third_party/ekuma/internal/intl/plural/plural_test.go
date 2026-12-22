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

func TestSelect(t *testing.T) {
	for _, tc := range []struct {
		locale  locale.CLDR
		ordinal bool
		s       string
		e       int
		want    string
	}{
		// "one" needs v = 0, so visible fraction digits matter.
		{
			locale: "en",
			s:      "1",
			want:   "one",
		},
		{
			locale: "en",
			s:      "1.0",
			want:   "other",
		},
		// The modulus of a long integer.
		{
			locale: "ru",
			s:      "100000000000000000000021",
			want:   "one",
		},
		{
			locale: "ru",
			s:      "1.5",
			want:   "other",
		},
		// A range of n excludes a number with a fraction.
		{
			locale: "cy",
			s:      "3",
			want:   "few",
		},
		{
			locale: "cy",
			s:      "3.5",
			want:   "other",
		},
		// The exponent of compact notation.
		{
			locale: "fr",
			s:      "1500000",
			want:   "other",
		},
		{
			locale: "fr",
			s:      "1500000",
			e:      6,
			want:   "many",
		},
		// Negative compact exponent must not collapse to 0 in e = 0 or e != 0..5.
		{
			locale: "fr",
			s:      "2",
			e:      -6,
			want:   "many",
		},
		{
			locale: "fr",
			s:      "2",
			e:      -1,
			want:   "many",
		},
		{
			locale: "fr",
			s:      "1000000",
			e:      -6,
			want:   "many",
		},
		{
			locale:  "en",
			ordinal: true,
			s:       "23",
			want:    "few",
		},
		// A locale without rules of its own uses those of its language.
		{
			locale: "pt-BR",
			s:      "0",
			want:   "one",
		},
		{
			locale: "pt-PT",
			s:      "0",
			want:   "other",
		},
		{
			locale: "sr-Latn",
			s:      "21",
			want:   "one",
		},
	} {
		if got := plural.Select(nil, tc.locale, tc.ordinal, tc.s, tc.e); got != tc.want {
			t.Errorf("Select(%q, %t, %q, %d): got %q, want %q", tc.locale, tc.ordinal, tc.s, tc.e, got, tc.want)
		}
	}
}

func TestNegativeExponentRelations(t *testing.T) {
	for _, tc := range []struct {
		rel  string
		e    int
		want bool
	}{
		{
			rel:  "e = 0",
			e:    -6,
			want: false,
		},
		{
			rel:  "e != 0..5",
			e:    -6,
			want: true,
		},
		{
			rel:  "c = 0",
			e:    -1,
			want: false,
		},
		{
			rel:  "c != 0..5",
			e:    -1,
			want: true,
		},
		{
			rel:  "e % 10 = 0",
			e:    -6,
			want: false,
		},
		{
			rel:  "e % 10 = 0",
			e:    -10,
			want: true,
		},
		{
			rel:  "e % 10 != 0..9",
			e:    -6,
			want: true,
		},
		{
			rel:  "e % 6 = 0",
			e:    -6,
			want: true,
		},
	} {
		if got := plural.MatchRelation(tc.rel, "1", tc.e); got != tc.want {
			t.Errorf("MatchRelation(%q, \"1\", %d): got %v, want %v", tc.rel, tc.e, got, tc.want)
		}
	}
}

func TestCategories(t *testing.T) {
	if got, want := plural.Categories("ar", false), []string{"zero", "one", "two", "few", "many", "other"}; !slices.Equal(got, want) {
		t.Errorf("Categories(ar): got %q, want %q", got, want)
	}
	if got, want := plural.Categories("ja", false), []string{"other"}; !slices.Equal(got, want) {
		t.Errorf("Categories(ja): got %q, want %q", got, want)
	}
	// Cornish (kw) uses mod 100000 in its plural rules.
	if got := plural.Select(nil, "kw", false, "20000", 0); got != "two" {
		t.Errorf("Select(kw, 20000) = %q, want %q", got, "two")
	}
	if got := plural.Select(nil, "kw", false, strings.Repeat("9", 100)+"20000", 0); got != "two" {
		t.Errorf("Select(kw, huge ...20000) = %q, want %q", got, "two")
	}
}

func TestSelectRange(t *testing.T) {
	for _, tc := range []struct {
		locale           locale.CLDR
		start, end, want string
	}{
		{
			locale: "lv",
			start:  "zero",
			end:    "one",
			want:   "one",
		},
		{
			locale: "en",
			start:  "one",
			end:    "other",
			want:   "other",
		},
		// No data for the pair.
		{
			locale: "en",
			start:  "few",
			end:    "many",
			want:   "many",
		},
	} {
		if got := plural.SelectRange(tc.locale, tc.start, tc.end); got != tc.want {
			t.Errorf("SelectRange(%q, %q, %q): got %q, want %q", tc.locale, tc.start, tc.end, got, tc.want)
		}
	}
}

func BenchmarkPluralSelectRange(b *testing.B) {
	for _, tc := range []struct {
		name       string
		locale     locale.CLDR
		start, end string
	}{
		{"en", "en", "one", "other"},
		{"ru", "ru", "one", "few"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = plural.SelectRange(tc.locale, tc.start, tc.end)
			}
		})
	}
}
