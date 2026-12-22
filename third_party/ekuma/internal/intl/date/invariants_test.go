// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/date"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/temporal"
)

func TestDateFormatAndRangeInvariants(t *testing.T) {
	locales := []string{"en-US", "ja-JP", "zh-CN", "ar-EG", "fa-IR", "th-TH", "cs-CZ", "de-DE", "fr-FR", "he-IL"}
	calendars := []string{"gregory", "iso8601", "japanese", "buddhist", "chinese", "hebrew", "persian", "islamic-civil"}
	compSets := []date.Components{
		{Year: "numeric", Month: "numeric", Day: "numeric"},
		{Year: "2-digit", Month: "2-digit", Day: "2-digit"},
		{Era: "short", Year: "numeric", Month: "short", Day: "numeric"},
		{Month: "long"},
		{Month: "2-digit", Day: "2-digit"},
		{Year: "numeric", Month: "long", Day: "numeric", Hour: "numeric", Minute: "numeric"},
		{Hour: "2-digit", Minute: "2-digit", Second: "2-digit", TimeZoneName: "short"},
	}
	// Includes BCE / negative years, epoch, and cross-year / cross-month pairs.
	const msPerDay = 86400000
	instants := []int64{
		-62167219200000, // 0000-01-01 (1 BC)
		-62482752000000, // -000010-01-01
		0,               // 1970-01-01
		1704067200000,   // 2024-01-01
		1710460800000,   // 2024-03-15
		1735689600000,   // 2025-01-01
	}

	for _, l := range locales {
		for _, cal := range calendars {
			nu := locale.NumberingSystemOf(locale.DataLocale(l))
			defHC, _, _ := date.HourCycles(l)
			for _, c := range compSets {
				f := date.NewFormat(l, cal, defHC, nu, c)
				fm := date.NewFormatter(f, nu, temporal.UTC)

				// Same-instant FormatRange must collapse to "shared" matching Format.
				for _, ts := range instants {
					single := fm.Format(ts, false)
					if len(single) == 0 {
						t.Fatalf("%s/%s %+v @ %d: empty Format parts", l, cal, c, ts)
					}
					rparts := fm.FormatRange(ts, ts, false)
					if len(rparts) != len(single) {
						t.Errorf("%s/%s %+v @ %d: FormatRange(t,t) len=%d, want %d", l, cal, c, ts, len(rparts), len(single))
						continue
					}
					for i := range single {
						if rparts[i].Type != single[i].Type || rparts[i].Value != single[i].Value || rparts[i].Source != "shared" {
							t.Errorf("%s/%s %+v @ %d part %d: got %+v, want shared %+v", l, cal, c, ts, i, rparts[i], single[i])
						}
					}
				}

				// Distinct-instant FormatRange must produce non-empty parts with valid sources.
				for i := 0; i+1 < len(instants); i++ {
					rparts := fm.FormatRange(instants[i], instants[i+1], false)
					if len(rparts) == 0 {
						t.Errorf("%s/%s %+v: empty FormatRange", l, cal, c)
					}
					var b strings.Builder
					for _, p := range rparts {
						if p.Source != "shared" && p.Source != "startRange" && p.Source != "endRange" {
							t.Errorf("%s/%s: invalid source %q", l, cal, p.Source)
						}
						b.WriteString(p.Value)
					}
					if b.Len() == 0 {
						t.Errorf("%s/%s %+v: FormatRange produced empty string", l, cal, c)
					}
				}
			}
		}
	}
	_ = msPerDay
}

func TestDateFormatRangeExtendsYearBeforeEra(t *testing.T) {
	// Regression test: when a day-only skeleton extends through month -> year -> era,
	// setSeparate must propagate the year-extended skeleton to calEra so cross-era ranges
	// include month, year, and era instead of falling back to day-only ("31 – 19").
	f := date.NewFormat("en-US", "gregory", "h12", "latn", date.Components{Day: "numeric"})
	fm := date.NewFormatter(f, "latn", temporal.UTC)
	parts := fm.FormatRange(-2208988800000, -8640000000000000, false)
	var b strings.Builder
	hasEra, hasYear, hasMonth, hasDay := false, false, false, false
	for _, p := range parts {
		b.WriteString(p.Value)
		switch p.Type {
		case "era":
			hasEra = true
		case "year":
			hasYear = true
		case "month":
			hasMonth = true
		case "day":
			hasDay = true
		}
	}
	if !hasEra || !hasYear || !hasMonth || !hasDay {
		t.Fatalf("FormatRange across eras with day-only skeleton got %q (parts=%+v), want era/year/month/day", b.String(), parts)
	}
}

func TestDateNegativeYearNoLeadingZeroBeforeMinus(t *testing.T) {
	// Regression invariant for 1d0ab8b: negative era years with 2-digit or padded year
	// must never emit leading zeros before the minus sign across calendars and numbering systems.
	const msYearNeg1 = -62167219200000 - 365*86400000 // ~ -000001
	const msYearNeg100 = -65322960000000              // ~ -000100
	for _, tc := range []struct {
		locale string
		cal    string
		nu     string
		ts     int64
	}{
		{"en-US", "buddhist", "latn", -80000000000000},
		{"ar-EG", "buddhist", "arab", -80000000000000},
		{"fa-IR", "persian", "arabext", -62167219200000},
		{"en-US", "iso8601", "latn", msYearNeg1},
		{"en-US", "iso8601", "latn", msYearNeg100},
	} {
		for _, yopt := range []string{"numeric", "2-digit"} {
			f := date.NewFormat(tc.locale, tc.cal, "h23", tc.nu, date.Components{Year: yopt, Month: "2-digit", Day: "2-digit"})
			fm := date.NewFormatter(f, tc.nu, temporal.UTC)
			for _, p := range fm.Format(tc.ts, false) {
				if p.Type != "year" {
					continue
				}
				if strings.HasPrefix(p.Value, "0-") || strings.HasPrefix(p.Value, "0\u2212") || strings.HasPrefix(p.Value, "٠-") {
					t.Errorf("%s/%s/%s (%s): leading zero before minus sign in year %q", tc.locale, tc.cal, tc.nu, yopt, p.Value)
				}
			}
		}
	}
}

func FuzzDatePattern(f *testing.F) {
	f.Add("en-US", "gregory", "yMMMd")
	f.Add("ja-JP", "japanese", "GyMMMd")
	f.Add("zh-CN", "chinese", "yMd")
	f.Add("fr-FR", "gregory", "yMMMMdjmm")
	f.Add("de-DE", "gregory", "EEEdMMMMyHm")
	f.Add("ar-EG", "islamic-civil", "yMMMdHms")

	locales := []string{"en-US", "ja-JP", "zh-CN", "ar-EG", "fr-FR", "de-DE", "th-TH", "cs-CZ", "he-IL"}
	cals := []string{"gregory", "iso8601", "japanese", "buddhist", "chinese", "hebrew", "persian", "islamic-civil"}

	f.Fuzz(func(t *testing.T, loc, cal, skel string) {
		if len(skel) == 0 || len(skel) > 32 {
			return
		}
		if !locale.IsAvailable(loc) {
			loc = locales[len(loc)%len(locales)]
		}
		foundCal := slices.Contains(cals, cal)
		if !foundCal {
			cal = cals[len(cal)%len(cals)]
		}
		// Keep skeleton to ASCII pattern letters so we exercise valid skeleton paths.
		var clean strings.Builder
		for i := range len(skel) {
			c := skel[i]
			if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' {
				clean.WriteByte(c)
			}
		}
		if clean.Len() == 0 {
			return
		}
		_ = date.PatternForSkeleton(loc, cal, clean.String(), false)
		_ = date.PatternForSkeleton(loc, cal, clean.String(), true)
	})
}

func FuzzDateFormat(f *testing.F) {
	f.Add(uint8(0), uint8(0), uint8(0), int64(1704067200000), int64(1710460800000))
	f.Add(uint8(1), uint8(2), uint8(3), int64(-62167219200000), int64(0))
	f.Add(uint8(3), uint8(5), uint8(6), int64(-100000000000000), int64(100000000000000))

	locales := []string{"en-US", "ja-JP", "zh-CN", "ar-EG", "fa-IR", "th-TH", "cs-CZ", "de-DE", "fr-FR"}
	cals := []string{"gregory", "iso8601", "japanese", "buddhist", "chinese", "hebrew", "persian", "islamic-civil"}
	compSets := []date.Components{
		{Year: "numeric", Month: "numeric", Day: "numeric"},
		{Year: "2-digit", Month: "2-digit", Day: "2-digit"},
		{Era: "short", Year: "numeric", Month: "short", Day: "numeric"},
		{Month: "long"},
		{Month: "2-digit", Day: "2-digit"},
		{Year: "numeric", Month: "long", Day: "numeric", Hour: "numeric", Minute: "numeric"},
		{Hour: "2-digit", Minute: "2-digit", Second: "2-digit", FractionalSecondDigits: 3},
	}
	const maxMs = 8640000000000000
	clampMs := func(x int64) int64 {
		if x < -maxMs {
			return -maxMs + (x % maxMs)
		}
		if x > maxMs {
			return x % maxMs
		}
		return x
	}

	f.Fuzz(func(t *testing.T, locIdx, calIdx, compIdx uint8, rawX, rawY int64) {
		l := locales[int(locIdx)%len(locales)]
		cal := cals[int(calIdx)%len(cals)]
		c := compSets[int(compIdx)%len(compSets)]
		x, y := clampMs(rawX), clampMs(rawY)
		if x > y {
			x, y = y, x
		}
		defHC, _, _ := date.HourCycles(l)
		nu := locale.NumberingSystemOf(locale.DataLocale(l))
		fmtObj := date.NewFormat(l, cal, defHC, nu, c)
		fm := date.NewFormatter(fmtObj, nu, temporal.UTC)
		if len(fm.Format(x, false)) == 0 {
			t.Fatalf("%s/%s: empty Format", l, cal)
		}
		if len(fm.FormatRange(x, y, false)) == 0 {
			t.Fatalf("%s/%s: empty FormatRange", l, cal)
		}
	})
}

func BenchmarkDateFormat(b *testing.B) {
	f := date.NewFormat("en-US", "gregory", "h12", "latn", date.Components{
		Year:   "numeric",
		Month:  "long",
		Day:    "numeric",
		Hour:   "numeric",
		Minute: "numeric",
	})
	fm := date.NewFormatter(f, "latn", temporal.UTC)
	b.ReportAllocs()
	for b.Loop() {
		_ = fm.Format(1704067200000, false)
	}
}

func BenchmarkDateFormatRange(b *testing.B) {
	f := date.NewFormat("en-US", "gregory", "h12", "latn", date.Components{
		Year:   "numeric",
		Month:  "short",
		Day:    "numeric",
		Hour:   "numeric",
		Minute: "numeric",
	})
	fm := date.NewFormatter(f, "latn", temporal.UTC)
	// Warm up lazy rangeFormat initialization.
	_ = fm.FormatRange(1704067200000, 1710460800000, false)
	b.ReportAllocs()
	for b.Loop() {
		_ = fm.FormatRange(1704067200000, 1710460800000, false)
	}
}

func BenchmarkDateNewFormatAndRangeInit(b *testing.B) {
	c := date.Components{
		Year:   "numeric",
		Month:  "short",
		Day:    "numeric",
		Hour:   "numeric",
		Minute: "numeric",
	}
	b.ReportAllocs()
	for b.Loop() {
		f := date.NewFormat("en-US", "gregory", "h12", "latn", c)
		fm := date.NewFormatter(f, "latn", temporal.UTC)
		_ = fm.FormatRange(1704067200000, 1710460800000, false)
	}
}
