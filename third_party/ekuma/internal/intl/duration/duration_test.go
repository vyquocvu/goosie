// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package duration_test

import (
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/duration"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

func TestDurationFormatInvariants(t *testing.T) {
	locales := []locale.CLDR{"en-US", "de-DE", "fr-FR", "ja-JP", "ar-EG", "sv-SE", "zh-Hans-CN"}
	styles := []string{"long", "short", "narrow", "digital"}
	sample := duration.Duration{0, 0, 0, 1, 2, 3, 4, 500, 0, 0}
	zero := duration.Duration{}
	neg := duration.Duration{0, 0, 0, 0, -1, -5, -9, 0, 0, 0}

	for _, l := range locales {
		df := duration.DigitalFormatOf(l)
		if df.HourMinuteSeparator == "" || df.MinuteSecondSeparator == "" {
			t.Errorf("%s: empty digital separator in %+v", l, df)
		}
		for _, style := range styles {
			opts := duration.Options{
				Locale:           l,
				NumberingSystem:  "latn",
				Style:            style,
				FractionalDigits: -1,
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
			for _, d := range []duration.Duration{sample, zero, neg} {
				if !d.IsValid() {
					t.Fatalf("expected valid duration %+v", d)
				}
				parts := opts.Format(&d)
				if d == zero && style != "digital" {
					if len(parts) != 0 {
						t.Errorf("%s/%s (zero): expected empty Format parts when all displays are auto, got %+v", l, style, parts)
					}
					continue
				}
				if len(parts) == 0 {
					t.Errorf("%s/%s (%+v): empty Format parts", l, style, d)
					continue
				}
				var b strings.Builder
				for _, p := range parts {
					if p.Type == "" {
						t.Errorf("%s/%s: empty part type in %+v", l, style, p)
					}
					b.WriteString(p.Value)
				}
				if b.Len() == 0 {
					t.Errorf("%s/%s (%+v): formatted to empty string", l, style, d)
				}
			}
		}
	}
}

func TestDurationIsValidRejectsMixedSigns(t *testing.T) {
	mixed := duration.Duration{0, 0, 0, 1, -1, 0, 0, 0, 0, 0}
	if mixed.IsValid() {
		t.Errorf("IsValid accepted mixed-sign duration %+v", mixed)
	}
}

func TestDurationIsValidBoundaries(t *testing.T) {
	maxSec := float64(int64(1)<<53 - 1)
	for _, tc := range []struct {
		name string
		d    duration.Duration
		want bool
	}{
		{name: "zero", d: duration.Duration{}, want: true},
		{name: "NaN", d: duration.Duration{math.NaN()}, want: false},
		{name: "posInf", d: duration.Duration{math.Inf(1)}, want: false},
		{name: "negInf", d: duration.Duration{0, 0, 0, 0, 0, 0, math.Inf(-1)}, want: false},
		{name: "maxYears", d: duration.Duration{(1 << 32) - 1}, want: true},
		{name: "overYears", d: duration.Duration{1 << 32}, want: false},
		{name: "negMaxMonths", d: duration.Duration{0, -((1 << 32) - 1)}, want: true},
		{name: "negOverWeeks", d: duration.Duration{0, 0, -(1 << 32)}, want: false},
		{name: "maxTime", d: duration.Duration{0, 0, 0, 0, 0, 0, maxSec, 999, 999, 999}, want: true},
		{name: "overTimeBy1Ns", d: duration.Duration{0, 0, 0, 0, 0, 0, maxSec, 999, 999, 1000}, want: false},
		{name: "negMaxTime", d: duration.Duration{0, 0, 0, 0, 0, 0, -maxSec, -999, -999, -999}, want: true},
		{name: "negOverTimeBy1Ns", d: duration.Duration{0, 0, 0, 0, 0, 0, -maxSec, -999, -999, -1000}, want: false},
		{name: "exact2Pow53Seconds", d: duration.Duration{0, 0, 0, 0, 0, 0, 1 << 53}, want: false},
		{name: "largeNanosecondsValid", d: duration.Duration{0, 0, 0, 0, 0, 0, 0, 0, 0, 9e24}, want: true},
		{name: "largeNanosecondsInvalid", d: duration.Duration{0, 0, 0, 0, 0, 0, 0, 0, 0, 1e25}, want: false},
	} {
		if got := tc.d.IsValid(); got != tc.want {
			t.Errorf("%s: IsValid(%+v) = %t, want %t", tc.name, tc.d, got, tc.want)
		}
	}
}

func TestDurationFormatterReuseAndConcurrency(t *testing.T) {
	df := duration.DigitalFormatOf("en-US")
	opts := duration.Options{
		Locale:           "en-US",
		NumberingSystem:  "latn",
		Style:            "long",
		FractionalDigits: -1,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		opts.Units[i] = duration.UnitOptions{Style: "long", Display: "auto"}
	}
	f := duration.NewFormatter(opts)
	samples := []duration.Duration{
		{},
		{0, 0, 0, 1, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 1, 2, 3, 4, 500, 0, 0},
		{0, 0, 0, 0, -1, -5, -9, 0, 0, 0},
	}
	want := make([][]duration.Part, len(samples))
	for i := range samples {
		want[i] = opts.Format(&samples[i])
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := range samples {
				d := samples[i]
				if got := f.Format(&d); !slices.Equal(got, want[i]) {
					t.Errorf("sample %d: got %+v, want %+v", i, got, want[i])
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkDurationIsValid(b *testing.B) {
	d := duration.Duration{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	b.ReportAllocs()
	for b.Loop() {
		if !d.IsValid() {
			b.Fatal("expected valid")
		}
	}
}

func BenchmarkDurationOptionsFormat(b *testing.B) {
	df := duration.DigitalFormatOf("en-US")
	opts := duration.Options{
		Locale:           "en-US",
		NumberingSystem:  "latn",
		Style:            "long",
		FractionalDigits: -1,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		opts.Units[i] = duration.UnitOptions{Style: "long", Display: "auto"}
	}
	d := duration.Duration{0, 0, 0, 1, 2, 3, 4, 500, 0, 0}
	b.ReportAllocs()
	for b.Loop() {
		_ = opts.Format(&d)
	}
}

func BenchmarkDurationFormatter(b *testing.B) {
	df := duration.DigitalFormatOf("en-US")
	opts := duration.Options{
		Locale:           "en-US",
		NumberingSystem:  "latn",
		Style:            "long",
		FractionalDigits: -1,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		opts.Units[i] = duration.UnitOptions{Style: "long", Display: "auto"}
	}
	f := duration.NewFormatter(opts)
	d := duration.Duration{0, 0, 0, 1, 2, 3, 4, 500, 0, 0}
	b.ReportAllocs()
	for b.Loop() {
		_ = f.Format(&d)
	}
}

func BenchmarkDurationFormatterFractional(b *testing.B) {
	df := duration.DigitalFormatOf("en-US")
	opts := duration.Options{
		Locale:           "en-US",
		NumberingSystem:  "latn",
		Style:            "short",
		FractionalDigits: -1,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		opts.Units[i] = duration.UnitOptions{Style: "short", Display: "auto"}
	}
	opts.Units[duration.Milliseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	opts.Units[duration.Microseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	opts.Units[duration.Nanoseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	f := duration.NewFormatter(opts)
	b.Run("ZeroSubseconds", func(b *testing.B) {
		d := duration.Duration{0, 0, 0, 0, 1, 2, 3, 0, 0, 0}
		b.ReportAllocs()
		for b.Loop() {
			_ = f.Format(&d)
		}
	})
	b.Run("NonZeroSubseconds", func(b *testing.B) {
		d := duration.Duration{0, 0, 0, 0, 1, 2, 3, 456, 789, 123}
		b.ReportAllocs()
		for b.Loop() {
			_ = f.Format(&d)
		}
	})
}

func TestDurationFractionalZeroSubseconds(t *testing.T) {
	df := duration.DigitalFormatOf("en-US")
	opts := duration.Options{
		Locale:           "en-US",
		NumberingSystem:  "latn",
		Style:            "short",
		FractionalDigits: 2,
		DigitalFormat:    df,
	}
	for i := range opts.Units {
		opts.Units[i] = duration.UnitOptions{Style: "short", Display: "auto"}
	}
	opts.Units[duration.Seconds] = duration.UnitOptions{Style: "short", Display: "always"}
	opts.Units[duration.Milliseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	opts.Units[duration.Microseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	opts.Units[duration.Nanoseconds] = duration.UnitOptions{Style: "fractional", Display: "auto"}
	f := duration.NewFormatter(opts)

	join := func(parts []duration.Part) string {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Value)
		}
		return b.String()
	}
	cases := []struct {
		name string
		d    duration.Duration
		want string
	}{
		{"positive_zero_sub", duration.Duration{0, 0, 0, 0, 0, 0, 5, 0, 0, 0}, "5.00 sec"},
		{"negative_zero_sub", duration.Duration{0, 0, 0, 0, 0, 0, -5, 0, 0, 0}, "-5.00 sec"},
		{"zero_always", duration.Duration{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "0.00 sec"},
		{"nonzero_sub", duration.Duration{0, 0, 0, 0, 0, 0, 5, 250, 0, 0}, "5.25 sec"},
		{"negative_nonzero_sub", duration.Duration{0, 0, 0, 0, 0, 0, -5, -250, 0, 0}, "-5.25 sec"},
	}
	for _, tc := range cases {
		if got := join(f.Format(&tc.d)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
