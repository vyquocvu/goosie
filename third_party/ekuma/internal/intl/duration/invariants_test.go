// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package duration_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/duration"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

func buildDurationOptions(loc locale.CLDR, style string, fracDigits int) duration.Options {
	df := duration.DigitalFormatOf(loc)
	opts := duration.Options{
		Locale:           loc,
		NumberingSystem:  "latn",
		Style:            style,
		FractionalDigits: fracDigits,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		if style == "digital" {
			switch i {
			case duration.Hours:
				if df.TwoDigitHours {
					opts.Units[i] = duration.UnitOptions{Style: "2-digit", Display: "always"}
				} else {
					opts.Units[i] = duration.UnitOptions{Style: "numeric", Display: "always"}
				}
			case duration.Minutes, duration.Seconds:
				opts.Units[i] = duration.UnitOptions{Style: "2-digit", Display: "always"}
			case duration.Milliseconds, duration.Microseconds, duration.Nanoseconds:
				opts.Units[i] = duration.UnitOptions{Style: "fractional", Display: "auto"}
			default:
				opts.Units[i] = duration.UnitOptions{Style: "short", Display: "auto"}
			}
		} else {
			opts.Units[i] = duration.UnitOptions{Style: style, Display: "auto"}
		}
	}
	return opts
}

func TestDurationBoundaryAndEquivalenceInvariants(t *testing.T) {
	locales := []locale.CLDR{"en", "fr", "sr", "ar", "ja", "de", "pl", "hi"}
	styles := []string{"long", "short", "narrow", "digital"}
	maxYear := float64((1 << 32) - 1)
	maxSec := float64(int64(1)<<53 - 1)

	cases := []struct {
		name     string
		d        duration.Duration
		negative bool
		allZero  bool
	}{
		{name: "all-zero", d: duration.Duration{}, allZero: true},
		{name: "neg-all-units", d: duration.Duration{-1, -2, -3, -4, -5, -6, -7, -8, -9, -10}, negative: true},
		{name: "neg-subseconds", d: duration.Duration{0, 0, 0, 0, 0, 0, -1, -500, -25, -5}, negative: true},
		{name: "only-years", d: duration.Duration{42}},
		{name: "only-nanoseconds", d: duration.Duration{0, 0, 0, 0, 0, 0, 0, 0, 0, 7}},
		{name: "mixed-zero-nonzero", d: duration.Duration{2, 0, 0, 0, 3, 0, 5, 0, 0, 123}},
		{name: "fractional-subseconds", d: duration.Duration{0, 0, 0, 0, 1, 2, 3, 456, 789, 12}},
		{name: "max-years", d: duration.Duration{maxYear, maxYear, maxYear}},
		{name: "neg-max-years", d: duration.Duration{-maxYear, 0, 0, 0, 0, 0, -1}, negative: true},
		{name: "max-safe-time", d: duration.Duration{0, 0, 0, 0, 0, 0, maxSec, 999, 999, 999}},
		{name: "neg-max-safe-time", d: duration.Duration{0, 0, 0, 0, 0, 0, -maxSec, -999, -999, -999}, negative: true},
		{name: "large-nanoseconds", d: duration.Duration{0, 0, 0, 0, 0, 0, 0, 0, 0, 9e24}},
	}

	validUnits := map[string]bool{
		"":            true,
		"year":        true,
		"month":       true,
		"week":        true,
		"day":         true,
		"hour":        true,
		"minute":      true,
		"second":      true,
		"millisecond": true,
		"microsecond": true,
		"nanosecond":  true,
	}

	for _, loc := range locales {
		for _, style := range styles {
			fracList := []int{-1}
			if style == "digital" {
				fracList = []int{-1, 0, 3, 9}
			}
			for _, fracDigits := range fracList {
				opts := buildDurationOptions(loc, style, fracDigits)
				fm := duration.NewFormatter(opts)
				for _, tc := range cases {
					if !tc.d.IsValid() {
						t.Fatalf("test case %s has invalid duration %+v", tc.name, tc.d)
					}
					got := fm.Format(&tc.d)
					want := opts.Format(&tc.d)
					if !slices.Equal(got, want) {
						t.Errorf("%s/%s/frac=%d (%s): Formatter.Format != Options.Format", loc, style, fracDigits, tc.name)
					}
					if tc.allZero && style != "digital" {
						if len(got) != 0 {
							t.Errorf("%s/%s (%s): expected empty parts, got %+v", loc, style, tc.name, got)
						}
						continue
					}
					if len(got) == 0 {
						t.Errorf("%s/%s/frac=%d (%s): empty parts", loc, style, fracDigits, tc.name)
						continue
					}

					minusSigns := 0
					var joined strings.Builder
					for _, p := range got {
						if p.Type == "" {
							t.Errorf("%s/%s/frac=%d (%s): empty part type in %+v", loc, style, fracDigits, tc.name, p)
						}
						if !validUnits[p.Unit] {
							t.Errorf("%s/%s/frac=%d (%s): invalid part unit %q", loc, style, fracDigits, tc.name, p.Unit)
						}
						if p.Type == "minusSign" {
							minusSigns++
						}
						joined.WriteString(p.Value)
					}
					if joined.Len() == 0 {
						t.Errorf("%s/%s/frac=%d (%s): empty formatted output", loc, style, fracDigits, tc.name)
					}
					if tc.negative && minusSigns != 1 {
						t.Errorf("%s/%s/frac=%d (%s): negative duration has %d minusSign parts, want 1 (parts=%+v)",
							loc, style, fracDigits, tc.name, minusSigns, got)
					}
					if !tc.negative && minusSigns != 0 {
						t.Errorf("%s/%s/frac=%d (%s): non-negative duration has %d minusSign parts, want 0",
							loc, style, fracDigits, tc.name, minusSigns)
					}
				}
			}
		}
	}
}
