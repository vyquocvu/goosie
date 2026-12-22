// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package temporal_test

import (
	"encoding/binary"
	"math"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/temporal"
)

func i128(s string) temporal.Int128 {
	b, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("bad integer " + s)
	}
	x, ok := temporal.Int128FromBig(b)
	if !ok {
		panic("integer out of range " + s)
	}
	return x
}

func TestInt128FromBigBounds(t *testing.T) {
	limit := new(big.Int).Lsh(big.NewInt(1), 127)
	min := new(big.Int).Neg(limit)
	for _, tc := range []struct {
		value *big.Int
		fits  bool
	}{
		{
			value: new(big.Int).Sub(min, big.NewInt(1)),
		},
		{
			value: min,
			fits:  true,
		},
		{
			value: new(big.Int).Sub(limit, big.NewInt(1)),
			fits:  true,
		},
		{
			value: limit,
		},
	} {
		b := new(big.Int).Set(tc.value)
		got, ok := temporal.Int128FromBig(b)
		if b.Cmp(tc.value) != 0 {
			t.Errorf("Int128FromBig(%v) changed its input to %v", tc.value, b)
		}
		if ok != tc.fits {
			t.Errorf("Int128FromBig(%v): got ok = %v, want %v", tc.value, ok, tc.fits)
		} else if ok && got.Big().Cmp(tc.value) != 0 {
			t.Errorf("Int128FromBig(%v).Big(): got %v, want %v", tc.value, got.Big(), tc.value)
		}
	}
}

// TestRangeLimits checks the limits of instants, date-times and year-months, and the values
// just beyond them.
func TestRangeLimits(t *testing.T) {
	for _, tc := range []struct {
		ns   string
		want bool
	}{
		{
			ns:   "8640000000000000000000",
			want: true,
		},
		{
			ns:   "8640000000000000000001",
			want: false,
		},
		{
			ns:   "-8640000000000000000000",
			want: true,
		},
		{
			ns:   "-8640000000000000000001",
			want: false,
		},
	} {
		if got := temporal.IsValidEpochNanoseconds(i128(tc.ns)); got != tc.want {
			t.Errorf("IsValidEpochNanoseconds(%s): got %v, want %v", tc.ns, got, tc.want)
		}
	}

	for _, tc := range []struct {
		dt   temporal.ISODateTime
		want bool
	}{
		{
			dt: temporal.ISODateTime{
				Date: temporal.ISODate{Year: -271821, Month: 4, Day: 19},
				Time: temporal.Time{Nanosecond: 1},
			},
			want: true,
		},
		{
			dt: temporal.ISODateTime{
				Date: temporal.ISODate{Year: -271821, Month: 4, Day: 19},
			},
			want: false,
		},
		{
			dt: temporal.ISODateTime{
				Date: temporal.ISODate{Year: 275760, Month: 9, Day: 13},
				Time: temporal.Time{Hour: 23, Minute: 59, Second: 59, Millisecond: 999, Microsecond: 999, Nanosecond: 999},
			},
			want: true,
		},
		{
			dt: temporal.ISODateTime{
				Date: temporal.ISODate{Year: 275760, Month: 9, Day: 14},
			},
			want: false,
		},
	} {
		if got := temporal.ISODateTimeWithinLimits(tc.dt); got != tc.want {
			t.Errorf("ISODateTimeWithinLimits(%v): got %v, want %v", tc.dt, got, tc.want)
		}
	}

	for _, tc := range []struct {
		d    temporal.ISODate
		want bool
	}{
		{
			d:    temporal.ISODate{Year: -271821, Month: 4, Day: 1},
			want: true,
		},
		{
			d:    temporal.ISODate{Year: -271821, Month: 3, Day: 1},
			want: false,
		},
		{
			d:    temporal.ISODate{Year: 275760, Month: 9, Day: 1},
			want: true,
		},
		{
			d:    temporal.ISODate{Year: 275760, Month: 10, Day: 1},
			want: false,
		},
	} {
		if got := temporal.ISOYearMonthWithinLimits(tc.d); got != tc.want {
			t.Errorf("ISOYearMonthWithinLimits(%v): got %v, want %v", tc.d, got, tc.want)
		}
	}

	// The epoch days of the limits round-trip through the date conversion.
	for _, days := range []int64{-100_000_001, -1, 0, 100_000_001} {
		d := temporal.EpochDaysToISODate(days)
		if got := d.EpochDays(); got != days {
			t.Errorf("EpochDays(EpochDaysToISODate(%d)): got %d (%v)", days, got, d)
		}
	}
}

// TestRoundingAtBoundaries checks the rounding modes at and around the halfway points, for
// negative values and for values beyond the range of int64.
func TestRoundingAtBoundaries(t *testing.T) {
	for _, tc := range []struct {
		x    int64
		mode temporal.RoundingMode
		want int64
	}{
		{x: 15, mode: temporal.RoundHalfEven, want: 20},
		{x: 25, mode: temporal.RoundHalfEven, want: 20},
		{x: -25, mode: temporal.RoundHalfEven, want: -20},
		{x: -15, mode: temporal.RoundHalfCeil, want: -10},
		{x: -15, mode: temporal.RoundHalfFloor, want: -20},
		{x: -15, mode: temporal.RoundHalfTrunc, want: -10},
		{x: -15, mode: temporal.RoundHalfExpand, want: -20},
		{x: -11, mode: temporal.RoundCeil, want: -10},
		{x: -11, mode: temporal.RoundFloor, want: -20},
		{x: -11, mode: temporal.RoundExpand, want: -20},
		{x: -19, mode: temporal.RoundTrunc, want: -10},
		{x: 14, mode: temporal.RoundHalfExpand, want: 10},
	} {
		if got := temporal.RoundNumberToIncrement(tc.x, 10, tc.mode); got != tc.want {
			t.Errorf("RoundNumberToIncrement(%d, 10, %s): got %d, want %d", tc.x, temporal.RoundingModeNames[tc.mode], got, tc.want)
		}
	}

	// Epoch nanoseconds before the epoch round as if they were positive: floor towards the
	// past, ceil towards the future.
	ns := i128("-8639999999999999999999")
	if got, want := temporal.RoundNumberToIncrementAsIfPositive(ns, temporal.NsPerSecond, temporal.RoundFloor), i128("-8640000000000000000000"); got.Cmp(want) != 0 {
		t.Errorf("RoundNumberToIncrementAsIfPositive(%v, floor): got %v, want %v", ns, got, want)
	}
	if got, want := temporal.RoundNumberToIncrementAsIfPositive(ns, temporal.NsPerSecond, temporal.RoundHalfTrunc), i128("-8640000000000000000000"); got.Cmp(want) != 0 {
		t.Errorf("RoundNumberToIncrementAsIfPositive(%v, halfTrunc): got %v, want %v", ns, got, want)
	}

	// An increment beyond int64, as rounding to a large number of days needs.
	increment := i128("86400000000000000000000")
	x := i128("43200000000000000000000")
	if got := temporal.RoundInt128ToIncrement(x, increment, temporal.RoundHalfEven); !got.IsZero() {
		t.Errorf("RoundInt128ToIncrement(%v, %v, halfEven): got %v, want 0", x, increment, got)
	}
	if got := temporal.RoundInt128ToIncrement(x.Neg(), increment, temporal.RoundHalfExpand); got.Cmp(increment.Neg()) != 0 {
		t.Errorf("RoundInt128ToIncrement(%v, %v, halfExpand): got %v, want %v", x.Neg(), increment, got, increment.Neg())
	}

	// The total is the Number nearest to the exact quotient, which dividing two Numbers would
	// miss: (2⁵³ + 1) × 10⁹ + 5 × 10⁸ ns is 2⁵³ + 1.5 s, which rounds to 2⁵³ + 2.
	d := temporal.Mul64(1<<53+1, temporal.NsPerSecond).Add(temporal.I128(500_000_000))
	if got, want := temporal.TotalTimeDuration(d, temporal.UnitSecond), float64(1<<53+2); got != want {
		t.Errorf("TotalTimeDuration(%v, second): got %v, want %v", d, got, want)
	}
}

func TestRoundInt128ToIncrementMinimum(t *testing.T) {
	increment := temporal.Mul64(math.MinInt64, math.MinInt64) // 2^126
	min := increment.MulInt64(-2)
	x := min.Add(temporal.I128(1))
	if got := temporal.RoundInt128ToIncrement(x, increment, temporal.RoundFloor); got.Cmp(min) != 0 {
		t.Errorf("RoundInt128ToIncrement(%v, %v, floor): got %v, want %v", x, increment, got, min)
	}
}

func TestRoundInt128ToLargeIncrement(t *testing.T) {
	x := temporal.Mul64(math.MinInt64, math.MinInt64) // 2^126
	increment := x.Add(temporal.I128(1))
	if got := temporal.RoundInt128ToIncrement(x, increment, temporal.RoundHalfExpand); got.Cmp(increment) != 0 {
		t.Errorf("RoundInt128ToIncrement(%v, %v, halfExpand) = %v, want %v", x, increment, got, increment)
	}
}

// zoneType is a local time type of a time zone.
type zoneType struct {
	offset int32
	abbr   string
}

// daylightSavingZone returns a time zone that is std except from start until end, two instants
// in Unix seconds, when it is dst. The data is built here so that the test does not depend on
// the time zone database of the machine.
func daylightSavingZone(t *testing.T, std, dst zoneType, start, end uint32) temporal.TimeZone {
	t.Helper()
	be := binary.BigEndian
	var b []byte
	b = append(b, "TZif"...)
	b = append(b, make([]byte, 16)...)
	// The counts of UT indicators, standard indicators, leap seconds, transitions, types and abbreviation bytes.
	for _, n := range []uint32{0, 0, 0, 2, 2, uint32(len(std.abbr) + len(dst.abbr) + 2)} {
		b = be.AppendUint32(b, n)
	}
	b = be.AppendUint32(b, start)
	b = be.AppendUint32(b, end)
	b = append(b, 1, 0)
	b = be.AppendUint32(b, uint32(std.offset))
	b = append(b, 0, 0)
	b = be.AppendUint32(b, uint32(dst.offset))
	b = append(b, 1, byte(len(std.abbr)+1))
	b = append(b, std.abbr+"\x00"+dst.abbr+"\x00"...)
	loc, err := time.LoadLocationFromTZData("Test/"+std.abbr, b)
	if err != nil {
		t.Fatalf("LoadLocationFromTZData: %v", err)
	}
	_, z, ok := datetime.ZoneOf(datetime.LocationZone(loc))
	if !ok {
		t.Fatalf("ZoneOf(%v): not a zone", loc)
	}
	return temporal.NamedTimeZone(loc.String(), z)
}

func dateTime(y, mo, d, h, mi int) temporal.ISODateTime {
	return temporal.ISODateTime{
		Date: temporal.ISODate{Year: y, Month: mo, Day: d},
		Time: temporal.Time{Hour: h, Minute: mi},
	}
}

func epochNs(sec int64) temporal.Int128 {
	return temporal.Mul64(sec, temporal.NsPerSecond)
}

// TestOffsetTransitions checks the local times at the transitions of a time zone: a skipped
// local time has no instant, a repeated one has two, disambiguation chooses among them, and
// the transitions are found strictly after and before an instant.
func TestOffsetTransitions(t *testing.T) {
	// Central Europe in 2021.
	const (
		start = 1616893200 // 2021-03-28T01:00:00Z
		end   = 1635642000 // 2021-10-31T01:00:00Z
	)
	cet := daylightSavingZone(t, zoneType{
		offset: 3600,
		abbr:   "CET",
	}, zoneType{
		offset: 7200,
		abbr:   "CEST",
	}, start, end)
	if got, want := cet.ID(), "Test/CET"; got != want {
		t.Errorf("ID: got %q, want %q", got, want)
	}

	skipped := dateTime(2021, 3, 28, 2, 30)
	if got, err := cet.PossibleEpochNanoseconds(skipped); err != nil || len(got) != 0 {
		t.Errorf("PossibleEpochNanoseconds(%v): got %v, %v, want none", skipped, got, err)
	}
	repeated := dateTime(2021, 10, 31, 2, 30)
	possible, err := cet.PossibleEpochNanoseconds(repeated)
	if err != nil || len(possible) != 2 || possible[0].Cmp(epochNs(end-1800)) != 0 || possible[1].Cmp(epochNs(end+1800)) != 0 {
		t.Errorf("PossibleEpochNanoseconds(%v): got %v, %v, want [%v %v]", repeated, possible, err, epochNs(end-1800), epochNs(end+1800))
	}

	for _, tc := range []struct {
		dt   temporal.ISODateTime
		d    temporal.Disambiguation
		want int64
	}{
		// A skipped time moves forward by the length of the gap, or backward for earlier.
		{dt: skipped, d: temporal.DisambiguationCompatible, want: start + 1800},
		{dt: skipped, d: temporal.DisambiguationLater, want: start + 1800},
		{dt: skipped, d: temporal.DisambiguationEarlier, want: start - 1800},
		{dt: repeated, d: temporal.DisambiguationCompatible, want: end - 1800},
		{dt: repeated, d: temporal.DisambiguationEarlier, want: end - 1800},
		{dt: repeated, d: temporal.DisambiguationLater, want: end + 1800},
	} {
		got, err := cet.EpochNanosecondsFor(tc.dt, tc.d)
		if err != nil || got.Cmp(epochNs(tc.want)) != 0 {
			t.Errorf("EpochNanosecondsFor(%v, %d): got %v, %v, want %v", tc.dt, tc.d, got, err, epochNs(tc.want))
		}
	}
	for _, dt := range []temporal.ISODateTime{skipped, repeated} {
		if _, err := cet.EpochNanosecondsFor(dt, temporal.DisambiguationReject); err == nil {
			t.Errorf("EpochNanosecondsFor(%v, reject): got no error", dt)
		}
	}

	for _, tc := range []struct {
		ns   temporal.Int128
		next bool
		want temporal.Int128
		ok   bool
	}{
		// The transitions are strictly after or before the instant, also by a nanosecond.
		{ns: epochNs(start), next: true, want: epochNs(end), ok: true},
		{ns: epochNs(start).Sub(temporal.I128(1)), next: true, want: epochNs(start), ok: true},
		{ns: epochNs(start), next: false, ok: false},
		{ns: epochNs(start).Add(temporal.I128(1)), next: false, want: epochNs(start), ok: true},
		{ns: epochNs(end).Add(temporal.I128(1)), next: true, ok: false},
	} {
		got, ok := cet.Transition(tc.ns, tc.next)
		if ok != tc.ok || (ok && got.Cmp(tc.want) != 0) {
			t.Errorf("Transition(%v, next: %v): got %v, %v, want %v, %v", tc.ns, tc.next, got, ok, tc.want, tc.ok)
		}
	}

	// Cuba in 2021, whose spring transition skips midnight, so the day starts at 01:00.
	cuba := daylightSavingZone(t, zoneType{
		offset: -5 * 3600,
		abbr:   "CST",
	}, zoneType{
		offset: -4 * 3600,
		abbr:   "CDT",
	},
		1615698000, // 2021-03-14T05:00:00Z
		1636261200, // 2021-11-07T05:00:00Z
	)
	got, err := cuba.StartOfDay(temporal.ISODate{Year: 2021, Month: 3, Day: 14})
	if err != nil || got.Cmp(epochNs(1615698000)) != 0 {
		t.Errorf("StartOfDay(2021-03-14): got %v, %v, want %v", got, err, epochNs(1615698000))
	}
}

// TestDurationLimits checks the limits of the time part of a duration, which are beyond the
// range of int64 nanoseconds.
func TestDurationLimits(t *testing.T) {
	maxSeconds := temporal.Duration{
		Seconds:     1<<53 - 1,
		Nanoseconds: 999_999_999,
	}
	if !temporal.IsValidDuration(&maxSeconds) {
		t.Errorf("IsValidDuration(%v): got false, want true", maxSeconds)
	}
	over := maxSeconds
	over.Nanoseconds++
	if temporal.IsValidDuration(&over) {
		t.Errorf("IsValidDuration(%v): got true, want false", over)
	}
	mixed := temporal.Duration{
		Hours:   1,
		Minutes: -1,
	}
	if temporal.IsValidDuration(&mixed) {
		t.Errorf("IsValidDuration(%v): got true, want false", mixed)
	}
	// The largest time duration balances to seconds exactly, but as nanoseconds it is the
	// Number nearest to it, which is 2⁵³ seconds and so out of range.
	id := temporal.ToInternalDurationRecord(&maxSeconds)
	d, err := temporal.TemporalDurationFromInternal(id, temporal.UnitSecond)
	want := temporal.Duration{
		Seconds:      1<<53 - 1,
		Milliseconds: 999,
		Microseconds: 999,
		Nanoseconds:  999,
	}
	if err != nil || d != want {
		t.Errorf("TemporalDurationFromInternal(second): got %v, %v, want %v", d, err, want)
	}
	if d, err := temporal.TemporalDurationFromInternal(id, temporal.UnitNanosecond); err == nil {
		t.Errorf("TemporalDurationFromInternal(nanosecond): got %v, want an error", d)
	}
}

// TestNamedZoneAtLimit checks that the local date-time of the earliest instant in a named time
// zone west of UTC, which falls on the day before the limit of epoch days, has that instant.
func TestNamedZoneAtLimit(t *testing.T) {
	// Pacific time.
	z := daylightSavingZone(t, zoneType{
		offset: -8 * 3600,
		abbr:   "PST",
	}, zoneType{
		offset: -7 * 3600,
		abbr:   "PDT",
	}, 1616893200, 1635642000)
	dt := dateTime(-271821, 4, 19, 16, 0)
	got, err := z.PossibleEpochNanoseconds(dt)
	want := temporal.Mul64(-100000000, temporal.NsPerDay)
	if err != nil || len(got) != 1 || got[0].Cmp(want) != 0 {
		t.Errorf("PossibleEpochNanoseconds(%v): got %v, %v, want [%v]", dt, got, err, want)
	}
}

func TestParsePolled(t *testing.T) {
	// The parsers poll over each long run of the grammar that they read.
	long := strings.Repeat("a", 1<<20)
	for _, tc := range []struct {
		name  string
		parse func(p poll.Poller) error
	}{
		{
			name: "annotation value",
			parse: func(p poll.Poller) error {
				_, err := temporal.ParseISODateTime(p, "2020-01-01[u-ca="+long+"]", temporal.GoalDateTime)
				return err
			},
		},
		{
			name: "annotation key",
			parse: func(p poll.Poller) error {
				_, err := temporal.ParseISODateTime(p, "2020-01-01["+long+"=b]", temporal.GoalDateTime)
				return err
			},
		},
		{
			name: "annotations",
			parse: func(p poll.Poller) error {
				_, err := temporal.ParseISODateTime(p, "2020-01-01"+strings.Repeat("[a=b]", 1<<18), temporal.GoalDateTime)
				return err
			},
		},
		{
			name: "time zone annotation",
			parse: func(p poll.Poller) error {
				_, err := temporal.ParseISODateTime(p, "2020-01-01T00:00["+long+"]", temporal.GoalZonedDateTime)
				return err
			},
		},
		{
			name: "time zone identifier",
			parse: func(p poll.Poller) error {
				_, _, _, err := temporal.ParseTimeZoneIdentifier(p, long)
				return err
			},
		},
		{
			name: "duration",
			parse: func(p poll.Poller) error {
				d, err := temporal.ParseTemporalDurationString(p, "P"+strings.Repeat("1", 1<<20)+"D")
				if err == nil && !math.IsInf(d.Days, 1) {
					t.Errorf("duration: got %v days, want +Inf", d.Days)
				}
				return err
			},
		},
		{
			name: "annotation value check",
			parse: func(p poll.Poller) error {
				temporal.IsAnnotationValue(p, long)
				return nil
			},
		},
	} {
		var polls int
		if err := tc.parse(poll.Func(func() { polls++ })); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if polls < 8 {
			t.Errorf("%s: got %d polls, want at least 8", tc.name, polls)
		}
	}
}

func BenchmarkTemporalFormat(b *testing.B) {
	dt := temporal.ISODateTime{
		Date: temporal.ISODate{Year: 2024, Month: 7, Day: 15},
		Time: temporal.Time{Hour: 14, Minute: 30, Second: 45, Millisecond: 123, Microsecond: 456, Nanosecond: 789},
	}
	epochNs := temporal.Mul64(1721053845123, 1e6)
	dur := &temporal.Duration{Years: 1, Months: 2, Days: 3, Hours: 4, Minutes: 5, Seconds: 6, Milliseconds: 700}
	b.Run("ISODateTime", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = temporal.ISODateTimeToString(dt, "iso8601", temporal.PrecisionAuto, temporal.ShowCalendarAuto)
		}
	})
	b.Run("Instant", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = temporal.TemporalInstantToString(epochNs, nil, temporal.PrecisionAuto)
		}
	})
	b.Run("ZonedDateTime", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = temporal.TemporalZonedDateTimeToString(epochNs, temporal.UTC, "iso8601", temporal.PrecisionAuto, temporal.ShowCalendarAuto, temporal.ShowTimeZoneAuto, true)
		}
	})
	b.Run("Duration", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = temporal.TemporalDurationToString(dur, temporal.PrecisionAuto)
		}
	})
}

func BenchmarkParseDateTimeUTCOffset(b *testing.B) {
	for _, s := range []string{"+09:30", "+09:30:45.123456", "-05:00"} {
		b.Run(s, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := temporal.ParseDateTimeUTCOffset(s); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkParseISODateTimeFraction(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := temporal.ParseISODateTime(nil, "2025-06-15T10:30:45.123456789+09:30", temporal.GoalDateTime); err != nil {
			b.Fatal(err)
		}
	}
}

func TestParseDateTimeUTCOffsetCases(t *testing.T) {
	valid := []struct {
		in   string
		want int64
	}{
		{"+00", 0},
		{"-00:00", 0},
		{"+09:30", (9*60 + 30) * 60 * temporal.NsPerSecond},
		{"-0530", -(5*60 + 30) * 60 * temporal.NsPerSecond},
		{"+01:02:03.4", ((1*60+2)*60+3)*temporal.NsPerSecond + 400_000_000},
		{"-010203,000000009", -(((1*60+2)*60+3)*temporal.NsPerSecond + 9)},
		{"+23:59:59.123456789", ((23*60+59)*60+59)*temporal.NsPerSecond + 123_456_789},
	}
	for _, tc := range valid {
		got, err := temporal.ParseDateTimeUTCOffset(tc.in)
		if err != nil {
			t.Errorf("ParseDateTimeUTCOffset(%q) error = %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseDateTimeUTCOffset(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "09:00", "+24:00", "+09:60", "+09:", "+09:30:", "+09:3045", "+0930:45", "+09:30:45.1234567890"} {
		if _, err := temporal.ParseDateTimeUTCOffset(bad); err == nil {
			t.Errorf("ParseDateTimeUTCOffset(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestUnitFromString(t *testing.T) {
	cases := []struct {
		in   string
		want temporal.Unit
		ok   bool
	}{
		{"year", temporal.UnitYear, true},
		{"years", temporal.UnitYear, true},
		{"month", temporal.UnitMonth, true},
		{"months", temporal.UnitMonth, true},
		{"week", temporal.UnitWeek, true},
		{"weeks", temporal.UnitWeek, true},
		{"day", temporal.UnitDay, true},
		{"days", temporal.UnitDay, true},
		{"hour", temporal.UnitHour, true},
		{"hours", temporal.UnitHour, true},
		{"minute", temporal.UnitMinute, true},
		{"minutes", temporal.UnitMinute, true},
		{"second", temporal.UnitSecond, true},
		{"seconds", temporal.UnitSecond, true},
		{"millisecond", temporal.UnitMillisecond, true},
		{"milliseconds", temporal.UnitMillisecond, true},
		{"microsecond", temporal.UnitMicrosecond, true},
		{"microseconds", temporal.UnitMicrosecond, true},
		{"nanosecond", temporal.UnitNanosecond, true},
		{"nanoseconds", temporal.UnitNanosecond, true},
		{"auto", temporal.UnitAuto, true},
		{"autos", 0, false},
		{"", 0, false},
		{"unset", 0, false},
		{"YEAR", 0, false},
		{"invalid", 0, false},
	}
	for _, tc := range cases {
		got, ok := temporal.UnitFromString(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("UnitFromString(%q) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSystemOffsetTimeZone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset int
		wantID string
	}{
		{name: "zero", offset: 0, wantID: "UTC"},
		{name: "sub-minute positive", offset: 30, wantID: "UTC"},
		{name: "sub-minute negative", offset: -30, wantID: "UTC"},
		{name: "one minute positive", offset: 60, wantID: "+00:01"},
		{name: "one minute negative", offset: -60, wantID: "-00:01"},
		{name: "max positive", offset: 23*3600 + 59*60, wantID: "+23:59"},
		{name: "max positive with extra seconds", offset: 23*3600 + 59*60 + 59, wantID: "+23:59"},
		{name: "max negative", offset: -(23*3600 + 59*60), wantID: "-23:59"},
		{name: "max negative with extra seconds", offset: -(23*3600 + 59*60 + 59), wantID: "-23:59"},
		{name: "out of range +24h", offset: 24 * 3600, wantID: "UTC"},
		{name: "out of range +25h", offset: 25 * 3600, wantID: "UTC"},
		{name: "out of range -24h", offset: -24 * 3600, wantID: "UTC"},
		{name: "out of range -25h", offset: -25 * 3600, wantID: "UTC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tz := datetime.LocationZone(time.FixedZone("CUSTOM", tc.offset))
			got := temporal.SystemOffsetTimeZone(tz, 0)
			if got.ID() != tc.wantID {
				t.Errorf("SystemOffsetTimeZone(offset=%d).ID() = %q, want %q", tc.offset, got.ID(), tc.wantID)
			}
			if _, _, _, err := temporal.ParseTimeZoneIdentifier(nil, got.ID()); err != nil {
				t.Errorf("ParseTimeZoneIdentifier(%q) failed: %v", got.ID(), err)
			}
		})
	}
}

func TestSystemTimeZoneNormalizesLinks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wantID  string
		wantUTC bool
	}{
		{
			name:   "US/Eastern",
			wantID: "America/New_York",
		},
		{
			name:   "Japan",
			wantID: "Asia/Tokyo",
		},
		{
			name:   "Asia/Calcutta",
			wantID: "Asia/Kolkata",
		},
		{
			name:    "Zulu",
			wantID:  "UTC",
			wantUTC: true,
		},
		{
			name:    "Universal",
			wantID:  "UTC",
			wantUTC: true,
		},
		{
			name:    "GMT0",
			wantID:  "UTC",
			wantUTC: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.name)
			if err != nil {
				t.Skipf("time.LoadLocation(%q): %v", tc.name, err)
			}
			got, ok := temporal.SystemTimeZone(datetime.LocationZone(loc))
			if !ok {
				t.Fatalf("SystemTimeZone(%q) returned ok=false", tc.name)
			}
			if got.ID() != tc.wantID {
				t.Errorf("SystemTimeZone(%q).ID() = %q, want %q", tc.name, got.ID(), tc.wantID)
			}
			if tc.wantUTC && got != temporal.UTC {
				t.Errorf("SystemTimeZone(%q) = %+v, want temporal.UTC", tc.name, got)
			}
		})
	}

	// Explicit named time zone lookup must preserve the caller-supplied link identifier.
	if z, ok := temporal.GetAvailableNamedTimeZone("Japan"); !ok || z.ID() != "Japan" {
		t.Errorf("GetAvailableNamedTimeZone(%q) = (%q, %v), want (%q, true)", "Japan", z.ID(), ok, "Japan")
	}
}

func TestParseTimeZoneIdentifierPollsSingleCharComponents(t *testing.T) {
	in := strings.Repeat("a/", 1<<16) + "a"
	var polls int
	if _, _, _, err := temporal.ParseTimeZoneIdentifier(poll.Func(func() { polls++ }), in); err != nil {
		t.Fatalf("ParseTimeZoneIdentifier: %v", err)
	}
	if polls == 0 {
		t.Error("ParseTimeZoneIdentifier did not poll on single-char slash-separated components")
	}

	type stop struct{}
	var stopped bool
	func() {
		defer func() {
			if _, ok := recover().(stop); ok {
				stopped = true
			}
		}()
		_, _, _, _ = temporal.ParseTimeZoneIdentifier(poll.Func(func() {
			panic(stop{})
		}), in)
	}()
	if !stopped {
		t.Error("ParseTimeZoneIdentifier did not stop on poll")
	}
}

func TestNonISOWithNilCalendars(t *testing.T) {
	d := temporal.ISODate{
		Year:  2026,
		Month: 12,
		Day:   14,
	}
	got := temporal.CalendarISOToDate("gregory", d)
	if got.Year != 2026 || got.Month != 12 || got.Day != 14 {
		t.Errorf("CalendarISOToDate(gregory) = %+v, want 2026-12-14", got)
	}
	if temporal.CalendarSupportsEra("japanese") {
		t.Error("CalendarSupportsEra(japanese) = true without registered calendars, want false")
	}
}

func TestDifferenceZonedDateTimeFallbackTransitions(t *testing.T) {
	const (
		spring = 1616893200 // 2021-03-28T01:00:00Z
		hour   = 3600
	)

	// 1. Midnight-crossing opposite-date fallback (+02:00 -> +00:00 at 2021-10-31T23:00:00Z).
	// Local time falls back from 2021-11-01T01:00:00+02:00 to 2021-10-31T23:00:00+00:00.
	midnightFallbackEnd := uint32(time.Date(2021, 10, 31, 23, 0, 0, 0, time.UTC).Unix())
	midnightZone := daylightSavingZone(t, zoneType{
		offset: 0,
		abbr:   "STD",
	}, zoneType{
		offset: 2 * hour,
		abbr:   "DST",
	}, spring, midnightFallbackEnd)

	// 2. Standard 1-hour fallback (-04:00 -> -05:00 at 2021-11-07T06:00:00Z).
	// Local time repeats 2021-11-07T01:00:00..02:00:00.
	dstFallbackEnd := uint32(time.Date(2021, 11, 7, 6, 0, 0, 0, time.UTC).Unix())
	dstZone := daylightSavingZone(t, zoneType{
		offset: -5 * hour,
		abbr:   "EST",
	}, zoneType{
		offset: -4 * hour,
		abbr:   "EDT",
	}, spring, dstFallbackEnd)

	// 3. Repeated-midnight fallback (-06:00 -> -07:00 at 2021-10-01T06:01:00Z).
	// Local time falls back from 2021-10-01T00:01:00-06:00 to 2021-09-30T23:01:00-07:00.
	phoenixLikeEnd := uint32(time.Date(2021, 10, 1, 6, 1, 0, 0, time.UTC).Unix())
	phoenixLikeZone := daylightSavingZone(t, zoneType{
		offset: -7 * hour,
		abbr:   "MST",
	}, zoneType{
		offset: -6 * hour,
		abbr:   "MDT",
	}, spring, phoenixLikeEnd)

	// 4. Synthetic >24h fallback (+14:00 -> -12:00, a 26-hour fallback at 2021-06-02T00:00:00Z).
	// Local time falls back from 2021-06-02T14:00:00+14:00 to 2021-06-01T12:00:00-12:00,
	// repeating 2021-06-01T12:00..2021-06-02T14:00 so 2021-06-02T13:00 disambiguates before
	// 2021-06-01T13:00-12:00.
	wideFallbackEnd := uint32(time.Date(2021, 6, 2, 0, 0, 0, 0, time.UTC).Unix())
	wideZone := daylightSavingZone(t, zoneType{
		offset: -12 * hour,
		abbr:   "WST",
	}, zoneType{
		offset: 14 * hour,
		abbr:   "WDT",
	}, spring, wideFallbackEnd)

	for _, tc := range []struct {
		name      string
		tz        temporal.TimeZone
		ns1       temporal.Int128
		ns2       temporal.Int128
		wantDate  temporal.DateDuration
		wantTime  temporal.Int128
		wantTotal float64
		hasTotal  bool
	}{
		{
			name:      "opposite-date fallback forward +1ns",
			tz:        midnightZone,
			ns1:       epochNs(int64(midnightFallbackEnd)).Sub(temporal.I128(1)),
			ns2:       epochNs(int64(midnightFallbackEnd)),
			wantTime:  temporal.I128(1),
			wantTotal: 1 / (26 * 3600 * 1e9),
			hasTotal:  true,
		},
		{
			name:     "opposite-date fallback backward -1ns",
			tz:       midnightZone,
			ns1:      epochNs(int64(midnightFallbackEnd)),
			ns2:      epochNs(int64(midnightFallbackEnd)).Sub(temporal.I128(1)),
			wantTime: temporal.I128(-1),
		},
		{
			name:     "second pass forward +23h",
			tz:       dstZone,
			ns1:      epochNs(int64(dstFallbackEnd) + 1800),
			ns2:      epochNs(int64(dstFallbackEnd) + 1800 + 23*hour),
			wantTime: temporal.Mul64(23, temporal.NsPerHour),
		},
		{
			name:     "second pass backward -24h",
			tz:       dstZone,
			ns1:      epochNs(int64(dstFallbackEnd)),
			ns2:      epochNs(int64(dstFallbackEnd) - 24*hour),
			wantTime: temporal.Mul64(-24, temporal.NsPerHour),
		},
		{
			name:     "backward 2-day across repeated midnight",
			tz:       phoenixLikeZone,
			ns1:      epochNs(int64(phoenixLikeEnd) + 24*hour + 3599),
			ns2:      epochNs(int64(phoenixLikeEnd) + 2699),
			wantTime: temporal.Mul64(-24*60-15, temporal.NsPerMinute),
		},
		{
			name:     "wide >24h fallback overshoot guard",
			tz:       wideZone,
			ns1:      epochNs(int64(wideFallbackEnd) + hour),
			ns2:      epochNs(int64(wideFallbackEnd) + hour + 47*hour + 1800),
			wantTime: temporal.Mul64(47*60+30, temporal.NsPerMinute),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, unit := range []temporal.Unit{temporal.UnitDay, temporal.UnitWeek, temporal.UnitMonth, temporal.UnitYear} {
				got, err := temporal.DifferenceZonedDateTimeWithRounding(
					tc.ns1, tc.ns2, tc.tz, "iso8601",
					unit, 1, temporal.UnitNanosecond, temporal.RoundTrunc,
				)
				if err != nil {
					t.Errorf("unit %v: DifferenceZonedDateTimeWithRounding error: %v", unit, err)
					continue
				}
				if got.Date != tc.wantDate || got.Time.Cmp(tc.wantTime) != 0 {
					t.Errorf("unit %v: got (%+v, %v), want (%+v, %v)", unit, got.Date, got.Time, tc.wantDate, tc.wantTime)
				}
				roundTrip, err := temporal.AddZonedDateTime(tc.ns1, tc.tz, "iso8601", got, temporal.OverflowConstrain)
				if err != nil {
					t.Errorf("unit %v: AddZonedDateTime error: %v", unit, err)
				} else if roundTrip.Cmp(tc.ns2) != 0 {
					t.Errorf("unit %v: round-trip got %v, want %v", unit, roundTrip, tc.ns2)
				}
			}
			if tc.hasTotal {
				gotTotal, err := temporal.DifferenceZonedDateTimeWithTotal(tc.ns1, tc.ns2, tc.tz, "iso8601", temporal.UnitDay)
				if err != nil {
					t.Errorf("DifferenceZonedDateTimeWithTotal error: %v", err)
				} else if gotTotal != tc.wantTotal {
					t.Errorf("DifferenceZonedDateTimeWithTotal = %g, want %g", gotTotal, tc.wantTotal)
				}
			}
		})
	}
}

func BenchmarkUnitFromString(b *testing.B) {
	for _, s := range []string{"nanosecond", "nanoseconds", "auto", "invalid"} {
		b.Run(s, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _ = temporal.UnitFromString(s)
			}
		})
	}
}
