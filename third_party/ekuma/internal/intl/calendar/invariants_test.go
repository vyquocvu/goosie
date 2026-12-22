// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package calendar_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/calendar"
	"github.com/hajimehoshi/ekuma/internal/temporal"
)

var nonISOCalendars = []string{
	"buddhist",
	"chinese",
	"coptic",
	"dangi",
	"ethioaa",
	"ethiopic",
	"gregory",
	"hebrew",
	"indian",
	"islamic-civil",
	"islamic-tbla",
	"islamic-umalqura",
	"japanese",
	"persian",
	"roc",
}

func TestCalendarDateInvariants(t *testing.T) {
	days := []int64{
		-100000001, -100000000, -99999999,
		-719162, -62571, -62948, -36524, -1, 0, 1,
		19797, 20000, 36525, 100000,
		99999999, 100000000,
	}
	for _, id := range nonISOCalendars {
		c := calendar.Lookup(id)
		tc := calendar.Temporal.Lookup(id)
		for _, day := range days {
			d := c.Date(day)
			if d.Month < 1 || d.Month > d.MonthsInYear {
				t.Errorf("%s day %d: month %d out of [1, %d]", id, day, d.Month, d.MonthsInYear)
			}
			if d.Day < 1 || d.Day > d.DaysInMonth {
				t.Errorf("%s day %d: day %d out of [1, %d]", id, day, d.Day, d.DaysInMonth)
			}
			if d.DayOfYear < 1 || d.DayOfYear > d.DaysInYear {
				t.Errorf("%s day %d: dayOfYear %d out of [1, %d]", id, day, d.DayOfYear, d.DaysInYear)
			}
			iso := temporal.EpochDaysToISODate(day)
			fields := &temporal.CalendarFields{
				Year:         float64(d.Year),
				HasYear:      true,
				Month:        float64(d.Month),
				HasMonth:     true,
				MonthCode:    d.MonthCode.String(),
				HasMonthCode: true,
				Day:          float64(d.Day),
				HasDay:       true,
			}
			if err := tc.ResolveFields(fields, temporal.FieldsDate); err != nil {
				t.Errorf("%s day %d (%+v): ResolveFields failed: %v", id, day, d, err)
				continue
			}
			roundtrip, err := tc.DateToISO(fields, temporal.OverflowReject)
			if err != nil {
				t.Errorf("%s day %d (%+v): DateToISO failed: %v", id, day, d, err)
				continue
			}
			if roundtrip != iso {
				t.Errorf("%s day %d: roundtrip got %v, want %v", id, day, roundtrip, iso)
			}
		}
		// Monotonicity across consecutive days around modern, historical, and extreme epochs.
		for _, base := range []int64{-100000001, -62948, -10, 19700, 99999990} {
			for delta := range int64(10) {
				a := base + delta
				b := a + 1
				if b > 100000000 {
					continue
				}
				da, db := c.Date(a), c.Date(b)
				if db.Year < da.Year || (db.Year == da.Year && db.DayOfYear != da.DayOfYear+1) {
					t.Errorf("%s days %d->%d: non-monotonic %+v -> %+v", id, a, b, da, db)
				}
			}
		}
	}
}

func TestCalendarAddUntilRoundtrip(t *testing.T) {
	pairs := [][2]int64{
		{-100000001, 100000000},
		{100000000, -100000001},
		{-62948, 20000},
		{20000, -62948},
		{19797, 20162},
		{0, 36525},
		{-1, 1},
	}
	units := []temporal.Unit{
		temporal.UnitYear,
		temporal.UnitMonth,
		temporal.UnitWeek,
		temporal.UnitDay,
	}
	for _, id := range nonISOCalendars {
		tc := calendar.Temporal.Lookup(id)
		for _, pair := range pairs {
			d1 := temporal.EpochDaysToISODate(pair[0])
			d2 := temporal.EpochDaysToISODate(pair[1])
			for _, u := range units {
				diff := tc.DateUntil(d1, d2, u)
				got, err := tc.DateAdd(d1, diff, temporal.OverflowConstrain)
				if err != nil {
					t.Errorf("%s %v -> %v (%v): DateAdd(%+v) failed: %v", id, d1, d2, u, diff, err)
					continue
				}
				if got != d2 {
					t.Errorf("%s %v -> %v (%v): DateAdd(DateUntil) = %v, want %v (diff=%+v)", id, d1, d2, u, got, d2, diff)
				}
			}
		}
	}
}

func TestCalendarNonexistentLeapMonthCodeWithExplicitMonth(t *testing.T) {
	// A leap monthCode that the year lacks matches the month of the month code it is
	// constrained to, and only overflow reject refuses it.
	tests := []struct {
		id    string
		year  float64
		month float64
		want  temporal.ISODate
	}{
		{
			id:    "chinese",
			year:  2021,
			month: 5,
			want:  temporal.ISODate{Year: 2021, Month: 6, Day: 10},
		},
		{
			id:    "hebrew",
			year:  5785,
			month: 6,
			want:  temporal.ISODate{Year: 2025, Month: 3, Day: 1},
		},
	}
	for _, tt := range tests {
		tc := calendar.Temporal.Lookup(tt.id)
		f := &temporal.CalendarFields{
			Year:         tt.year,
			HasYear:      true,
			Month:        tt.month,
			HasMonth:     true,
			MonthCode:    "M05L",
			HasMonthCode: true,
			Day:          1,
			HasDay:       true,
		}
		if err := tc.ResolveFields(f, temporal.FieldsDate); err != nil {
			t.Errorf("%s: ResolveFields: %v", tt.id, err)
			continue
		}
		if got, err := tc.DateToISO(f, temporal.OverflowConstrain); err != nil || got != tt.want {
			t.Errorf("%s: DateToISO with constrain: got %v, %v, want %v", tt.id, got, err, tt.want)
		}
		if _, err := tc.DateToISO(f, temporal.OverflowReject); err == nil {
			t.Errorf("%s: DateToISO with reject accepted M05L", tt.id)
		}
		if _, err := tc.MonthDayToISOReferenceDate(f, temporal.OverflowReject); err == nil {
			t.Errorf("%s: MonthDayToISOReferenceDate with reject accepted M05L", tt.id)
		}
	}
}

func FuzzCalendarArithmetic(f *testing.F) {
	f.Add(uint8(0), int64(0), int64(19797), uint8(0))
	f.Add(uint8(1), int64(-100000001), int64(100000000), uint8(1))
	f.Add(uint8(7), int64(-62948), int64(20000), uint8(2))
	f.Add(uint8(12), int64(-36524), int64(36525), uint8(3))

	units := []temporal.Unit{
		temporal.UnitYear,
		temporal.UnitMonth,
		temporal.UnitWeek,
		temporal.UnitDay,
	}
	const (
		minDay = -100000001
		maxDay = 100000000
		span   = maxDay - minDay + 1
	)
	clampDay := func(x int64) int64 {
		r := x % span
		if r < 0 {
			r += span
		}
		return minDay + r
	}
	f.Fuzz(func(t *testing.T, calIdx uint8, raw1, raw2 int64, unitIdx uint8) {
		id := nonISOCalendars[int(calIdx)%len(nonISOCalendars)]
		tc := calendar.Temporal.Lookup(id)
		day1 := clampDay(raw1)
		day2 := clampDay(raw2)
		d1 := temporal.EpochDaysToISODate(day1)
		d2 := temporal.EpochDaysToISODate(day2)
		u := units[int(unitIdx)%len(units)]

		diff := tc.DateUntil(d1, d2, u)
		got, err := tc.DateAdd(d1, diff, temporal.OverflowConstrain)
		if err != nil {
			t.Fatalf("%s %v -> %v (%v): DateAdd(%+v) error: %v", id, d1, d2, u, diff, err)
		}
		if got != d2 {
			t.Fatalf("%s %v -> %v (%v): DateAdd(DateUntil) = %v, want %v (diff=%+v)", id, d1, d2, u, got, d2, diff)
		}
	})
}
