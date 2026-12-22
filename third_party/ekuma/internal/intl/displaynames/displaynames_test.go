// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package displaynames_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/displaynames"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

func TestDisplayNamesBasicAndFallbacks(t *testing.T) {
	for _, short := range []bool{false, true} {
		n := displaynames.New("en", short)
		if v, ok := n.Region("US"); !ok || v == "" {
			t.Errorf("Region(US, short=%v) = (%q, %v)", short, v, ok)
		}
		if v, ok := n.Script("Latn"); !ok || v == "" {
			t.Errorf("Script(Latn, short=%v) = (%q, %v)", short, v, ok)
		}
		if v, ok := n.Calendar("gregory"); !ok || v == "" {
			t.Errorf("Calendar(gregory, short=%v) = (%q, %v)", short, v, ok)
		}
		if v, ok := n.Currency("USD"); !ok || v == "" {
			t.Errorf("Currency(USD, short=%v) = (%q, %v)", short, v, ok)
		}
		for _, field := range []string{"era", "year", "quarter", "month", "weekOfYear", "weekday", "day", "dayPeriod", "hour", "minute", "second", "timeZoneName"} {
			if !displaynames.IsDateTimeField(field) {
				t.Errorf("IsDateTimeField(%q) = false", field)
			}
			for _, style := range []string{"long", "short", "narrow"} {
				if v, ok := n.DateTimeField(field, style); !ok || v == "" {
					t.Errorf("DateTimeField(%q, %q) = (%q, %v)", field, style, v, ok)
				}
			}
		}
	}
}

func TestDisplayNamesUntranslatedRegularVariantUsesCode(t *testing.T) {
	// Regression invariant for cd23f86: untranslated regular variants qualify the language
	// name using their canonical subtag instead of failing.
	n := displaynames.New("en", false)
	tag, ok := locale.Parse(nil, "sl-rozaj")
	if !ok {
		t.Fatal("Parse(sl-rozaj) failed")
	}
	v, ok := n.Language(tag.Canonicalize(nil).LanguageID, true)
	if !ok || v == "" {
		t.Fatalf("Language(sl-rozaj) = (%q, %v), want non-empty", v, ok)
	}
	// Unknown non-regular variant must report false.
	badTag, ok := locale.Parse(nil, "en-zzzzzzzz")
	if !ok {
		t.Fatal("Parse(en-zzzzzzzz) failed")
	}
	if badV, ok := n.Language(badTag.Canonicalize(nil).LanguageID, false); ok {
		t.Errorf("Language(en-zzzzzzzz) unexpectedly succeeded with %q", badV)
	}
	if v != "Slovenian (Resian)" {
		t.Errorf("Language(sl-rozaj) = %q, want %q", v, "Slovenian (Resian)")
	}
}

func TestDisplayNamesLanguageBrackets(t *testing.T) {
	cases := []struct {
		locale  locale.CLDR
		code    string
		dialect bool
		want    string
	}{
		{
			locale:  "fr",
			code:    "lu",
			dialect: false,
			want:    "luba-katanga (kiluba)",
		},
		{
			locale:  "ja",
			code:    "pt-PT",
			dialect: true,
			want:    "ポルトガル語 (イベリア半島)",
		},
		{
			locale:  "en",
			code:    "sl-rozaj",
			dialect: true,
			want:    "Slovenian (Resian)",
		},
		{
			locale:  "fr",
			code:    "lu-CD",
			dialect: false,
			want:    "luba-katanga (kiluba) (Congo-Kinshasa)",
		},
		{
			locale:  "ja",
			code:    "pt-PT-valencia",
			dialect: true,
			want:    "ポルトガル語 (イベリア半島) (バレンシア方言)",
		},
		{
			locale:  "en",
			code:    "en-MM",
			dialect: false,
			want:    "English (Myanmar [Burma])",
		},
	}
	for _, tc := range cases {
		n := displaynames.New(tc.locale, false)
		tag, ok := locale.Parse(nil, tc.code)
		if !ok {
			t.Fatalf("Parse(%q) failed", tc.code)
		}
		got, ok := n.Language(tag.Canonicalize(nil).LanguageID, tc.dialect)
		if !ok || got != tc.want {
			t.Errorf("DisplayNames(%q).Language(%q, dialect=%v) = (%q, %v), want (%q, true)", tc.locale, tc.code, tc.dialect, got, ok, tc.want)
		}
	}
}

func BenchmarkDisplayNamesLanguage(b *testing.B) {
	n := displaynames.New("en", false)
	for _, code := range []string{"en-US", "en-Latn-US", "sl-Latn-SI-rozaj"} {
		tag, ok := locale.Parse(nil, code)
		if !ok {
			b.Fatalf("Parse(%q) failed", code)
		}
		id := tag.Canonicalize(nil).LanguageID
		b.Run(code, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, ok := n.Language(id, false); !ok {
					b.Fatalf("Language(%q) failed", code)
				}
			}
		})
	}
}
