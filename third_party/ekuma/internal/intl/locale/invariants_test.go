// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package locale_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

func TestLocaleCanonicalizeIdempotency(t *testing.T) {
	tags := []string{
		"en", "en-US", "en-Latn-US", "und", "und-Zzzz", "und-ZZ", "und-Zzzz-ZZ",
		"sr-Cyrl-RS", "sh", "zh-Hans-CN", "zh-TW", "ja-JP-u-ca-japanese",
		"th-TH-u-rg-uszzzz", "en-GB-u-rg-jpzzzz", "de-DE-u-sd-deby",
		"en-u-rg-ukzzzz", "en-u-rg-840zzzz", "en-u-ca-islamicc-nu-latn",
		"hy-arevmda", "art-lojban", "i-klingon", "sgn-BE-FR",
		"en-US-u-attr2-attr1-nu-arab-ca-gregory-x-private",
		"und-t-en-d0-ascii",
	}
	for _, raw := range tags {
		c1, ok := locale.Canonicalize(nil, raw)
		if !ok {
			// Skip structurally invalid grandfathered/legacy tags if any.
			continue
		}
		c2, ok := locale.Canonicalize(nil, c1)
		if !ok {
			t.Fatalf("Canonicalize(%q) = %q failed to re-canonicalize", raw, c1)
		}
		if c1 != c2 {
			t.Errorf("Canonicalize not idempotent for %q: %q -> %q", raw, c1, c2)
		}
	}
}

func TestLocaleRGOverrideMatchesTargetRegion(t *testing.T) {
	// Regional preferences with -u-rg-XXzzzz must match the preferences of region XX
	// regardless of the base tag's region (even when XX inherits CLDR "001").
	bases := []string{"th-TH", "en-US", "ja-JP", "ar-EG", "de-DE", "fr-FR"}
	targets := []string{"US", "GB", "JP", "TH", "FR", "DE", "001", "AU", "IN"}
	for _, base := range bases {
		lang, _, _ := strings.Cut(base, "-")
		for _, target := range targets {
			rgTag, ok := locale.Parse(nil, base+"-u-rg-"+strings.ToLower(target)+"zzzz")
			if !ok {
				t.Fatalf("Parse rg tag for %s / %s failed", base, target)
			}
			rgTag = rgTag.Canonicalize(nil)
			directTag, ok := locale.Parse(nil, lang+"-"+target)
			if !ok {
				t.Fatalf("Parse direct tag for %s / %s failed", lang, target)
			}
			directTag = directTag.Canonicalize(nil)

			if got, want := rgTag.EffectiveRegion(), directTag.EffectiveRegion(); got != want {
				t.Errorf("%s EffectiveRegion: got %q, want %q", rgTag.String(nil), got, want)
			}
			if got, want := locale.CalendarsOf(rgTag), locale.CalendarsOf(directTag); !slices.Equal(got, want) {
				t.Errorf("%s CalendarsOf: got %v, want %v", rgTag.String(nil), got, want)
			}
			if got, want := locale.HourCyclesOf(rgTag), locale.HourCyclesOf(directTag); !slices.Equal(got, want) {
				t.Errorf("%s HourCyclesOf: got %v, want %v", rgTag.String(nil), got, want)
			}
			gFirst, gMin := locale.WeekRules(rgTag)
			wFirst, wMin := locale.WeekRules(directTag)
			if gFirst != wFirst || gMin != wMin {
				t.Errorf("%s WeekRules: got (%d,%d), want (%d,%d)", rgTag.String(nil), gFirst, gMin, wFirst, wMin)
			}
		}
	}
}

func TestLocalePlaceholderSubtagsMatchOmitted(t *testing.T) {
	// "Zzzz" and "ZZ" placeholders must be treated as unspecified in AddLikelySubtags.
	cases := [][2]string{
		{"en-Zzzz", "en"},
		{"en-ZZ", "en"},
		{"en-Zzzz-ZZ", "en"},
		{"zh-Zzzz-TW", "zh-TW"},
		{"zh-Hans-ZZ", "zh-Hans"},
		{"und-Zzzz", "und"},
		{"und-ZZ", "und"},
		{"und-Zzzz-ZZ", "und"},
		{"sr-Zzzz-RS", "sr-RS"},
	}
	for _, tc := range cases {
		a, ok := locale.Parse(nil, tc[0])
		if !ok {
			t.Fatalf("Parse(%q) failed", tc[0])
		}
		b, ok := locale.Parse(nil, tc[1])
		if !ok {
			t.Fatalf("Parse(%q) failed", tc[1])
		}
		maxA, okA := locale.AddLikelySubtags(a.Canonicalize(nil).LanguageID)
		maxB, okB := locale.AddLikelySubtags(b.Canonicalize(nil).LanguageID)
		if okA != okB || maxA.Language != maxB.Language || maxA.Script != maxB.Script || maxA.Region != maxB.Region {
			t.Errorf("AddLikelySubtags(%q) = (%+v, %v), want same as %q = (%+v, %v)", tc[0], maxA, okA, tc[1], maxB, okB)
		}
	}
}

func TestLocaleBestFitAtLeastAsGoodAsLookup(t *testing.T) {
	// Whenever lookup finds a supported locale for a single request, best fit must also
	// support it (ECMA-402 invariant verified in 96d189a).
	requests := []string{
		"ha-Arab", "und-Zzzz", "en-Latn-US", "zh-Hans-SG", "zh-Hant-HK",
		"sr-Latn-ME", "pt-PT", "es-419", "fr-CA", "de-AT", "ja-Jpan-JP",
		"en-Brai-US", "fr-Cyrl-FR", "ar-Latn-EG",
	}
	for _, req := range requests {
		c, ok := locale.Canonicalize(nil, req)
		if !ok {
			t.Fatalf("Canonicalize(%q) failed", req)
		}
		lookup := locale.SupportedLocales(nil, []string{c}, false)
		bestFit := locale.SupportedLocales(nil, []string{c}, true)
		if len(lookup) > 0 && len(bestFit) == 0 {
			t.Errorf("request %q: lookup supported %v, but bestFit returned empty", req, lookup)
		}
	}
}

func TestLocaleKeywordEditingPreservesOtherExtensions(t *testing.T) {
	tag, ok := locale.Parse(nil, "th-TH-u-hc-h12-rg-uszzzz-t-en-x-priv")
	if !ok {
		t.Fatal("Parse failed")
	}
	noHC := tag.WithoutKeyword("hc")
	if _, ok := noHC.Keyword("hc"); ok {
		t.Errorf("WithoutKeyword(hc) kept hc in %q", noHC.String(nil))
	}
	if v, ok := noHC.Keyword("rg"); !ok || v != "uszzzz" {
		t.Errorf("WithoutKeyword(hc) lost rg in %q", noHC.String(nil))
	}
	if got := noHC.EffectiveRegion(); got != "US" {
		t.Errorf("WithoutKeyword(hc) EffectiveRegion = %q, want US", got)
	}
	withNU := noHC.WithKeyword("nu", "arab")
	if v, ok := withNU.Keyword("nu"); !ok || v != "arab" {
		t.Errorf("WithKeyword(nu, arab) = %q", withNU.String(nil))
	}
	if got, want := withNU.String(nil), "th-TH-t-en-u-nu-arab-rg-uszzzz-x-priv"; got != want {
		t.Errorf("WithKeyword string = %q, want %q", got, want)
	}
	// Removing all keywords clears HasUnicode when there are no attributes.
	onlyHC, ok := locale.Parse(nil, "en-US-u-hc-h23")
	if !ok {
		t.Fatal("Parse failed")
	}
	if got := onlyHC.WithoutKeyword("hc").String(nil); got != "en-US" {
		t.Errorf("WithoutKeyword(hc) on en-US-u-hc-h23 = %q, want en-US", got)
	}
}

func TestLocaleHourCyclesRGOverride(t *testing.T) {
	cases := []struct {
		raw        string
		wantCycles []string
		wantRegion string
	}{
		{
			raw:        "en-US-u-rg-aqzzzz",
			wantCycles: []string{"h23"},
			wantRegion: "AQ",
		},
		{
			raw:        "ar-EG-u-rg-aqzzzz",
			wantCycles: []string{"h23"},
			wantRegion: "AQ",
		},
		{
			raw:        "en-001",
			wantCycles: []string{"h12"},
			wantRegion: "001",
		},
		{
			raw:        "en-GB-u-rg-001zzzz",
			wantCycles: []string{"h12"},
			wantRegion: "001",
		},
		{
			raw:        "en-US-u-rg-gbzzzz",
			wantCycles: []string{"h23"},
			wantRegion: "GB",
		},
		{
			raw:        "en-GB-u-rg-uszzzz",
			wantCycles: []string{"h12"},
			wantRegion: "US",
		},
		{
			raw:        "en-US-u-rg-xzzzzz",
			wantCycles: []string{"h12"},
			wantRegion: "US",
		},
		{
			raw:        "en-US-u-rg-zzzzzz",
			wantCycles: []string{"h12"},
			wantRegion: "US",
		},
	}
	for _, tc := range cases {
		tag, ok := locale.Parse(nil, tc.raw)
		if !ok {
			t.Fatalf("Parse(%q) failed", tc.raw)
		}
		tag = tag.Canonicalize(nil)
		if got := locale.HourCyclesOf(tag); !slices.Equal(got, tc.wantCycles) {
			t.Errorf("HourCyclesOf(%q) = %v, want %v", tc.raw, got, tc.wantCycles)
		}
		if got := tag.EffectiveRegion(); got != tc.wantRegion {
			t.Errorf("EffectiveRegion(%q) = %q, want %q", tc.raw, got, tc.wantRegion)
		}
	}
}

func FuzzLocaleCanonicalize(f *testing.F) {
	seeds := []string{
		"en-US",
		"zh-Hans-CN",
		"th-TH-u-rg-uszzzz",
		"und-Zzzz-ZZ",
		"en-u-sd-usca-ca-gregory",
		"sr-Cyrl-YU",
		"en-GB-oed",
		"aa-bb-cc",
		"en-u-rg-840zzzz",
		"en-t-de-DE-m0-ungegn",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 256 {
			return
		}
		c1, ok := locale.Canonicalize(nil, s)
		if !ok {
			return
		}
		c2, ok := locale.Canonicalize(nil, c1)
		if !ok {
			t.Fatalf("Canonicalize(%q) = %q is not valid on re-parse", s, c1)
		}
		if c1 != c2 {
			t.Fatalf("Canonicalize not idempotent: %q -> %q -> %q", s, c1, c2)
		}
		tag, ok := locale.Parse(nil, c1)
		if !ok {
			t.Fatalf("Parse(%q) failed after Canonicalize", c1)
		}
		// Exercise preference helpers to ensure no panics on arbitrary canonical tags.
		_ = tag.EffectiveRegion()
		_ = locale.CalendarsOf(tag)
		_ = locale.HourCyclesOf(tag)
		_, _ = locale.WeekRules(tag)
		_ = locale.TextDirectionOf(tag)
	})
}

func FuzzLocaleMatch(f *testing.F) {
	f.Add("ha-Arab", "en-US")
	f.Add("und-Zzzz", "ja-JP")
	f.Add("zh-Hant-HK", "en")
	f.Add("pt-PT", "en-GB")
	f.Add("en-u-rg-gbzzzz", "de-DE")
	f.Fuzz(func(t *testing.T, req, def string) {
		if len(req) > 128 || len(def) > 64 {
			return
		}
		creq, ok := locale.Canonicalize(nil, req)
		if !ok {
			return
		}
		cdef, ok := locale.Canonicalize(nil, def)
		if !ok {
			cdef = "en"
		}
		if !locale.IsAvailable(cdef) {
			cdef = "en"
		}
		lookup := locale.SupportedLocales(nil, []string{creq}, false)
		bestFit := locale.SupportedLocales(nil, []string{creq}, true)
		if len(lookup) > 0 && len(bestFit) == 0 {
			t.Fatalf("req=%q: lookup=%v but bestFit empty", creq, lookup)
		}
		resLookup := locale.ResolveLocale(nil, []string{creq}, cdef, false, nil)
		resBest := locale.ResolveLocale(nil, []string{creq}, cdef, true, nil)
		if resLookup.Locale == "" || resBest.Locale == "" {
			t.Fatalf("req=%q def=%q: empty resolved locale: lookup=%+v best=%+v", creq, cdef, resLookup, resBest)
		}
	})
}

func BenchmarkResolveLocale(b *testing.B) {
	req := []string{"ja-JP-u-ca-japanese-hc-h23-nu-latn"}
	keys := []locale.ExtensionKey{
		{
			Key: "ca",
			Values: func(l string) []string {
				t, _ := locale.Parse(nil, l)
				cals := locale.CalendarsOf(t)
				if len(cals) == 0 {
					return locale.Calendars
				}
				return append([]string{cals[0]}, locale.Calendars...)
			},
		},
		{
			Key: "hc",
			Values: func(string) []string {
				return []string{"", "h11", "h12", "h23", "h24"}
			},
		},
		{
			Key: "nu",
			Values: func(l string) []string {
				return append([]string{locale.NumberingSystemOf(locale.DataLocale(l))}, locale.NumberingSystems()...)
			},
		},
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = locale.ResolveLocale(nil, req, "en-US", true, keys)
	}
}
