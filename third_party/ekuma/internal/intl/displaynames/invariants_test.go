// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package displaynames_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/displaynames"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestDisplayNamesInvariants(t *testing.T) {
	locales := []locale.CLDR{
		"en", "fr", "es", "ar", "de", "ja", "pl", "ru", "sl", "sr", "hi", "zh-Hans", "he",
	}
	regions := []string{"US", "JP", "GB", "001", "419", "ZZ", "999", "", "INVALID", strings.Repeat("A", 128)}
	scripts := []string{"Latn", "Cyrl", "Arab", "Hans", "Hant", "Jpan", "Zzzz", "", "XXXX"}
	calendars := []string{"gregory", "iso8601", "japanese", "hebrew", "islamic-civil", "persian", "chinese", "", "invalid-cal"}
	currencies := []string{"USD", "EUR", "JPY", "GBP", "INR", "XXX", "", "999", "TOOLONG"}
	dtFields := []string{
		"era", "year", "quarter", "month", "weekOfYear", "weekday",
		"day", "dayPeriod", "hour", "minute", "second", "timeZoneName",
	}
	dtStyles := []string{"long", "short", "narrow"}
	langCodes := []string{
		"en", "en-US", "en-Latn-US", "zh-Hans", "zh-Hant-TW",
		"sr-Latn-RS", "sl-rozaj", "fr-CA", "ar-EG", "und", "en-zzzzzzzz",
	}
	poisonCodes := []string{
		"",
		strings.Repeat("x", 256),
		string(wtf8.FromUTF16([]uint16{0xD800})),
		"{0}",
	}

	for _, loc := range locales {
		for _, short := range []bool{false, true} {
			n := displaynames.New(loc, short)
			for _, code := range regions {
				if v, ok := n.Region(code); ok && v == "" {
					t.Errorf("%s(short=%v).Region(%q) returned ok=true with empty value", loc, short, code)
				}
			}
			for _, code := range scripts {
				if v, ok := n.Script(code); ok && v == "" {
					t.Errorf("%s(short=%v).Script(%q) returned ok=true with empty value", loc, short, code)
				}
			}
			for _, code := range calendars {
				if v, ok := n.Calendar(code); ok && v == "" {
					t.Errorf("%s(short=%v).Calendar(%q) returned ok=true with empty value", loc, short, code)
				}
			}
			for _, code := range currencies {
				if v, ok := n.Currency(code); ok && v == "" {
					t.Errorf("%s(short=%v).Currency(%q) returned ok=true with empty value", loc, short, code)
				}
			}
			for _, field := range dtFields {
				if !displaynames.IsDateTimeField(field) {
					t.Errorf("IsDateTimeField(%q) = false, want true", field)
				}
				for _, style := range dtStyles {
					v, ok := n.DateTimeField(field, style)
					if !ok || v == "" {
						t.Errorf("%s(short=%v).DateTimeField(%q, %q) = (%q, %v), want non-empty", loc, short, field, style, v, ok)
					}
				}
			}
			for _, bad := range poisonCodes {
				if displaynames.IsDateTimeField(bad) {
					t.Errorf("IsDateTimeField(%q) = true, want false", bad)
				}
				_, _ = n.Region(bad)
				_, _ = n.Script(bad)
				_, _ = n.Calendar(bad)
				_, _ = n.Currency(bad)
				_, _ = n.DateTimeField(bad, "long")
			}
			for _, raw := range langCodes {
				tag, ok := locale.Parse(nil, raw)
				if !ok {
					t.Fatalf("locale.Parse(%q, nil) failed", raw)
				}
				id := tag.Canonicalize(nil).LanguageID
				for _, dialect := range []bool{false, true} {
					if v, ok := n.Language(id, dialect); ok && v == "" {
						t.Errorf("%s(short=%v).Language(%q, dialect=%v) returned ok=true with empty value", loc, short, raw, dialect)
					}
				}
			}
		}
	}
}
