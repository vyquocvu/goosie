// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl_test

import (
	"strings"
	"testing"

	intlbuiltin "github.com/hajimehoshi/ekuma/internal/builtin/intl"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
)

func TestReltimePatternsInvariants(t *testing.T) {
	locales := []locale.CLDR{
		"en-US", "fr-FR", "es-ES", "ar-EG", "de-DE", "ja-JP",
		"pl-PL", "ru-RU", "sl-SI", "sr-Cyrl-RS", "hi-IN", "zh-Hans-CN", "he-IL",
	}
	units := []string{"year", "quarter", "month", "week", "day", "hour", "minute", "second"}
	styles := []string{"long", "short", "narrow"}
	cats := []string{"zero", "one", "two", "few", "many", "other", "", "unknown"}
	offsets := []string{
		"-2", "-1", "0", "-0", "1", "2", "1e20", "1e25", "", "abc",
		strings.Repeat("9", 100),
	}
	numericValues := []string{"0", "-0", "1", "-1", "1e20", "1e25", "1e308", "-1e308"}
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}

	for _, loc := range locales {
		for _, unit := range units {
			for _, style := range styles {
				ps := intlbuiltin.RelTimePatternsOf(loc, unit, style)
				for _, past := range []bool{false, true} {
					for _, cat := range cats {
						p := ps.Pattern(past, cat)
						if p == "" {
							t.Errorf("%s/%s/%s past=%v cat=%q: empty pattern", loc, unit, style, past, cat)
						}
						if cat == "other" && !strings.Contains(p, "{0}") {
							t.Errorf("%s/%s/%s past=%v cat=other: pattern %q missing {0}", loc, unit, style, past, p)
						}
					}
				}
				for _, off := range offsets {
					if name, ok := ps.Named(off); ok && name == "" {
						t.Errorf("%s/%s/%s Named(%q): ok=true with empty string", loc, unit, style, off)
					}
				}
				for _, raw := range numericValues {
					x := number.Parse(nil, raw)
					s, e := number.FormatForPlural(loc, "standard", false, digits, x)
					cat := plural.Select(nil, loc, false, s, e)
					p := ps.Pattern(strings.HasPrefix(raw, "-"), cat)
					if p == "" {
						t.Errorf("%s/%s/%s (%s -> %s): empty pattern", loc, unit, style, raw, cat)
					}
				}
			}
		}
	}
	if got, ok := intlbuiltin.RelTimePatternsOf("en-US", "day", "long").Named("-1"); !ok || got != "yesterday" {
		t.Errorf("en-US day -1: got (%q, %v), want (\"yesterday\", true)", got, ok)
	}
}
