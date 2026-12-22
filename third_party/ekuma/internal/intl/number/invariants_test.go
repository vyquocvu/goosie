// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package number_test

import (
	"math"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
)

var invariantLocales = []locale.CLDR{
	"en-US", "fr-FR", "es-ES", "ar-EG", "de-DE", "ja-JP",
	"pl-PL", "ru-RU", "sl-SI", "sr-Cyrl-RS", "hi-IN",
}

type poisonDecimal struct {
	name string
	val  number.Decimal
}

func poisonDecimals() []poisonDecimal {
	raws := []string{
		"0", "-0", "1", "-1", "2", "12.345", "-1234.5", "1000", "1500000", "999999.9",
		"1e-308", "5e-324", "1e20", "1e21", "1e25", "1e26", "1e308", "-1e308",
		"Infinity", "-Infinity", "NaN",
	}
	out := make([]poisonDecimal, 0, len(raws)+2)
	for _, s := range raws {
		out = append(out, poisonDecimal{name: s, val: number.Parse(nil, s)})
	}
	hugeInt := "1" + strings.Repeat("0", 500)
	out = append(out,
		poisonDecimal{name: "10^500", val: number.FromInteger(nil, hugeInt)},
		poisonDecimal{name: "-10^500", val: number.FromInteger(nil, "-"+hugeInt)},
	)
	return out
}

func isBidiControl(r rune) bool {
	switch r {
	case '\u061c', '\u200e', '\u200f', '\u202a', '\u202b', '\u202c', '\u202d', '\u202e',
		'\u2066', '\u2067', '\u2068', '\u2069':
		return true
	}
	return false
}

func TestNumberFormatPartsAndPluralInvariants(t *testing.T) {
	notations := []string{"standard", "scientific", "engineering", "compact"}
	styles := []string{"decimal", "percent", "currency", "unit"}
	inputs := poisonDecimals()

	for _, l := range invariantLocales {
		for _, style := range styles {
			for _, notation := range notations {
				opts := &number.Options{
					Locale:                l,
					NumberingSystem:       "latn",
					Style:                 style,
					Currency:              "USD",
					CurrencyDisplay:       "symbol",
					CurrencySign:          "standard",
					Unit:                  "meter",
					UnitDisplay:           "short",
					Notation:              notation,
					CompactDisplay:        "short",
					UseGrouping:           "auto",
					SignDisplay:           "auto",
					MinimumIntegerDigits:  1,
					MinimumFractionDigits: 0,
					MaximumFractionDigits: 2,
					RoundingType:          number.FractionDigits,
					RoundingIncrement:     1,
					RoundingMode:          "halfExpand",
				}
				fm := number.NewFormatter(opts)
				for _, in := range inputs {
					x := in.val
					parts := fm.Format(nil, x)
					if len(parts) == 0 {
						t.Fatalf("%s/%s/%s (%s): empty parts", l, style, notation, in.name)
					}
					if got, want := mustFormatToString(fm, nil, x), number.String(nil, parts); got != want {
						t.Errorf("%s/%s/%s (%s): FormatToString=%q != join(Format)=%q", l, style, notation, in.name, got, want)
					}
					// Bidi controls must be emitted as literal parts, never inside percentSign.
					for _, p := range parts {
						if p.Type == "percentSign" {
							for _, r := range p.Value {
								if isBidiControl(r) {
									t.Errorf("%s/%s/%s (%s): bidi control %U inside percentSign %q", l, style, notation, in.name, r, p.Value)
								}
							}
						}
					}
				}
				// Range invariants on finite pairs.
				x, y := number.Parse(nil, "1"), number.Parse(nil, "1500")
				rparts, _ := fm.FormatRangeLimited(nil, x, y, math.MaxInt, math.MaxInt)
				if len(rparts) == 0 {
					t.Errorf("%s/%s/%s: empty FormatRange", l, style, notation)
				}
				for _, p := range rparts {
					if p.Source != "shared" && p.Source != "startRange" && p.Source != "endRange" {
						t.Errorf("%s/%s/%s: invalid RangePart source %q", l, style, notation, p.Source)
					}
				}
			}
		}
	}
}

func TestFormatWithOptionsEquivalence(t *testing.T) {
	inputs := poisonDecimals()
	baseOpts := &number.Options{
		Locale:                "en-US",
		NumberingSystem:       "latn",
		Style:                 "decimal",
		Currency:              "USD",
		CurrencyDisplay:       "symbol",
		CurrencySign:          "standard",
		Unit:                  "meter",
		UnitDisplay:           "short",
		Notation:              "standard",
		CompactDisplay:        "short",
		UseGrouping:           "auto",
		SignDisplay:           "auto",
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 2,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}

	for _, loc := range []locale.CLDR{"en-US", "fr-FR", "ar-EG", "pl-PL", "hi-IN"} {
		b := *baseOpts
		b.Locale = loc
		base := number.NewFormatter(&b)

		var cases []number.Options
		// Eligible fast-path combinations: same locale & numbering system, standard notation, decimal/unit style.
		for _, style := range []string{"decimal", "unit"} {
			for _, grouping := range []string{"", "always", "auto", "min2"} {
				o := b
				o.Style = style
				o.UseGrouping = grouping
				o.Unit = "kilometer"
				o.UnitDisplay = "long"
				o.SignDisplay = "always"
				o.MinimumIntegerDigits = 2
				o.MinimumFractionDigits = 1
				o.MaximumFractionDigits = 3
				cases = append(cases, o)
			}
		}
		// Fallback combinations: different locale, numbering system, style, or notation.
		diffLoc := b
		diffLoc.Locale = "de-DE"
		diffNu := b
		diffNu.NumberingSystem = "arab"
		curr := b
		curr.Style = "currency"
		curr.CurrencyDisplay = "name"
		pct := b
		pct.Style = "percent"
		compact := b
		compact.Notation = "compact"
		sci := b
		sci.Notation = "scientific"
		cases = append(cases, diffLoc, diffNu, curr, pct, compact, sci)

		for i := range cases {
			o := &cases[i]
			fresh := number.NewFormatter(o)
			for _, in := range inputs {
				got := base.FormatWithOptions(nil, o, in.val)
				want := fresh.Format(nil, in.val)
				if !slices.Equal(got, want) {
					t.Errorf("base=%s target=%s/%s/%s/%s (%s): FormatWithOptions=%+v != NewFormatter.Format=%+v",
						loc, o.Locale, o.NumberingSystem, o.Style, o.Notation, in.name, got, want)
				}
			}
		}
	}
}

func TestPluralFormatterMatchesFormatForPlural(t *testing.T) {
	var finiteInputs []poisonDecimal
	for _, in := range poisonDecimals() {
		if in.val.IsNaN() || in.val.IsInf() {
			continue
		}
		finiteInputs = append(finiteInputs, in)
	}

	digitConfigs := []number.Digits{
		{
			MinimumIntegerDigits:  1,
			MinimumFractionDigits: 0,
			MaximumFractionDigits: 2,
			RoundingType:          number.FractionDigits,
			RoundingIncrement:     1,
			RoundingMode:          "halfExpand",
		},
		{
			MinimumIntegerDigits:  2,
			MinimumFractionDigits: 2,
			MaximumFractionDigits: 4,
			RoundingType:          number.FractionDigits,
			RoundingIncrement:     5,
			RoundingMode:          "halfEven",
		},
		{
			MinimumSignificantDigits: 2,
			MaximumSignificantDigits: 4,
			RoundingType:             number.SignificantDigits,
			RoundingIncrement:        1,
			RoundingMode:             "halfExpand",
		},
		{
			MinimumIntegerDigits:     1,
			MinimumFractionDigits:    0,
			MaximumFractionDigits:    2,
			MinimumSignificantDigits: 1,
			MaximumSignificantDigits: 3,
			RoundingType:             number.MorePrecision,
			RoundingIncrement:        1,
			RoundingMode:             "halfExpand",
		},
		{
			MinimumIntegerDigits:     1,
			MinimumFractionDigits:    0,
			MaximumFractionDigits:    2,
			MinimumSignificantDigits: 1,
			MaximumSignificantDigits: 3,
			RoundingType:             number.LessPrecision,
			RoundingIncrement:        1,
			RoundingMode:             "floor",
		},
	}

	type notationCase struct {
		notation    string
		compactLong bool
	}
	notations := []notationCase{
		{"standard", false},
		{"scientific", false},
		{"engineering", false},
		{"compact", false},
		{"compact", true},
	}

	for _, loc := range invariantLocales {
		for _, nc := range notations {
			for _, digits := range digitConfigs {
				pf := number.NewPluralFormatter(loc, nc.notation, nc.compactLong, digits)
				for _, in := range finiteInputs {
					gotS, gotE := pf.Format(in.val)
					wantS, wantE := number.FormatForPlural(loc, nc.notation, nc.compactLong, digits, in.val)
					if gotS != wantS || gotE != wantE {
						t.Errorf("%s/%s(long=%v)/rt=%d (%s): PluralFormatter.Format=(%q, %d) != FormatForPlural=(%q, %d)",
							loc, nc.notation, nc.compactLong, digits.RoundingType, in.name, gotS, gotE, wantS, wantE)
					}
				}
			}
		}
	}
}

func TestHugeExponentBoundedFormatting(t *testing.T) {
	hugeValues := []poisonDecimal{
		{name: "1e308", val: number.Parse(nil, "1e308")},
		{name: "-1e308", val: number.Parse(nil, "-1e308")},
		{name: "1e100000", val: number.Parse(nil, "1e100000")},
		{name: "-1e100000", val: number.Parse(nil, "-1e100000")},
		{name: "10^500", val: number.FromInteger(nil, "1"+strings.Repeat("0", 500))},
	}
	locales := []locale.CLDR{"en-US", "fr-FR", "ar-EG", "pl-PL", "ru-RU", "sl-SI"}
	notations := []string{"scientific", "engineering"}

	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}

	for _, loc := range locales {
		for _, notation := range notations {
			pf := number.NewPluralFormatter(loc, notation, false, digits)
			for _, style := range []string{"decimal", "unit", "currency"} {
				opts := &number.Options{
					Locale:                loc,
					NumberingSystem:       "latn",
					Style:                 style,
					Currency:              "USD",
					CurrencyDisplay:       "name",
					CurrencySign:          "standard",
					Unit:                  "meter",
					UnitDisplay:           "long",
					Notation:              notation,
					UseGrouping:           "auto",
					SignDisplay:           "auto",
					MinimumIntegerDigits:  1,
					MinimumFractionDigits: 0,
					MaximumFractionDigits: 3,
					RoundingType:          number.FractionDigits,
					RoundingIncrement:     1,
					RoundingMode:          "halfExpand",
				}
				fm := number.NewFormatter(opts)
				for _, hv := range hugeValues {
					parts := fm.Format(nil, hv.val)
					if len(parts) == 0 {
						t.Fatalf("%s/%s/%s (%s): empty parts", loc, style, notation, hv.name)
					}
					out := number.String(nil, parts)
					if len(out) > 512 {
						t.Errorf("%s/%s/%s (%s): output unexpectedly large (%d bytes)", loc, style, notation, hv.name, len(out))
					}
					s, e := pf.Format(hv.val)
					if s == "" || len(s) > 64 {
						t.Errorf("%s/%s PluralFormatter(%s): unexpected formatted string %q (exp %d)", loc, notation, hv.name, s, e)
					}
					if cat := plural.Select(nil, loc, false, s, e); cat == "" {
						t.Errorf("%s/%s plural.Select(%q, %d, nil): empty category", loc, notation, s, e)
					}
				}
			}
		}
	}

	// Verify allocations remain O(1) with respect to exponent magnitude.
	opts := &number.Options{
		Locale:                "fr-FR",
		NumberingSystem:       "latn",
		Style:                 "currency",
		Currency:              "USD",
		CurrencyDisplay:       "name",
		CurrencySign:          "standard",
		Notation:              "scientific",
		UseGrouping:           "auto",
		SignDisplay:           "auto",
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 2,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	fm := number.NewFormatter(opts)
	pf := number.NewPluralFormatter("fr-FR", "scientific", false, digits)
	huge := number.Parse(nil, "1e100000")
	if allocs := testing.AllocsPerRun(5, func() {
		_ = fm.Format(nil, huge)
	}); allocs > 500 {
		t.Errorf("Formatter.Format(1e100000) allocated %.0f times, want <= 500", allocs)
	}
	if allocs := testing.AllocsPerRun(5, func() {
		_, _ = pf.Format(huge)
	}); allocs > 200 {
		t.Errorf("PluralFormatter.Format(1e100000) allocated %.0f times, want <= 200", allocs)
	}
}

func TestNumberFormatForPluralMatchesNotationScaling(t *testing.T) {
	// Regression invariant for ca64185: FormatForPlural must scale scientific, engineering,
	// and compact values consistently with plural selection across notations.
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 2,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	for _, tc := range []struct {
		locale      locale.CLDR
		notation    string
		compactLong bool
		in          string
		wantCat     string
	}{
		{"en", "compact", false, "1000", "other"}, // "1K" has exponent 3 -> plural uses 1e3 (1000 -> other)
		{"fr", "compact", true, "1000000", "many"},
		{"en", "scientific", false, "1000", "other"},
		{"en", "engineering", false, "1000", "other"},
		{"en", "standard", false, "1", "one"},
	} {
		s, e := number.FormatForPlural(tc.locale, tc.notation, tc.compactLong, digits, number.Parse(nil, tc.in))
		if s == "" {
			t.Errorf("%+v: empty formatted string", tc)
			continue
		}
		for _, r := range s {
			if !unicode.IsDigit(r) && r != '.' {
				t.Errorf("%+v: unexpected rune %q in FormatForPlural string %q", tc, r, s)
			}
		}
		if got := plural.Select(nil, tc.locale, false, s, e); got != tc.wantCat {
			t.Errorf("%+v: FormatForPlural=(%q, %d) -> plural %q, want %q", tc, s, e, got, tc.wantCat)
		}
	}
}

func FuzzNumberFormat(f *testing.F) {
	f.Add("1234.567", uint8(0), uint8(0), uint8(0))
	f.Add("-0", uint8(1), uint8(1), uint8(2))
	f.Add("1e21", uint8(2), uint8(2), uint8(3))
	f.Add("999999.999", uint8(3), uint8(3), uint8(1))
	f.Add("NaN", uint8(0), uint8(0), uint8(0))
	f.Add("-Infinity", uint8(1), uint8(2), uint8(1))

	locales := []locale.CLDR{"en-US", "ar-EG", "de-DE", "fr-FR", "ja-JP", "pl-PL", "sr-Cyrl-RS"}
	styles := []string{"decimal", "percent", "currency", "unit"}
	notations := []string{"standard", "scientific", "engineering", "compact"}

	f.Fuzz(func(t *testing.T, raw string, locIdx, styleIdx, notIdx uint8) {
		if len(raw) > 64 {
			return
		}
		x := number.Parse(nil, raw)
		opts := &number.Options{
			Locale:                locales[int(locIdx)%len(locales)],
			NumberingSystem:       "latn",
			Style:                 styles[int(styleIdx)%len(styles)],
			Currency:              "USD",
			CurrencyDisplay:       "symbol",
			CurrencySign:          "standard",
			Unit:                  "meter",
			UnitDisplay:           "short",
			Notation:              notations[int(notIdx)%len(notations)],
			CompactDisplay:        "short",
			UseGrouping:           "auto",
			SignDisplay:           "auto",
			MinimumIntegerDigits:  1,
			MinimumFractionDigits: 0,
			MaximumFractionDigits: 3,
			RoundingType:          number.FractionDigits,
			RoundingIncrement:     1,
			RoundingMode:          "halfExpand",
		}
		fm := number.NewFormatter(opts)
		parts := fm.Format(nil, x)
		joined := number.String(nil, parts)
		if got := mustFormatToString(fm, nil, x); got != joined {
			t.Fatalf("FormatToString(%q) = %q != join(Format) = %q", raw, got, joined)
		}
		if !x.IsNaN() {
			rparts, _ := fm.FormatRangeLimited(nil, x, x, math.MaxInt, math.MaxInt)
			var b strings.Builder
			for _, p := range rparts {
				b.WriteString(p.Value)
			}
			if b.Len() == 0 {
				t.Fatalf("FormatRange(%q, %q) produced empty output", raw, raw)
			}
		}
	})
}
