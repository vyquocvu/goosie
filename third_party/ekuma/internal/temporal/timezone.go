// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package temporal

import (
	"math"
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

// TimeZone is an available time zone: UTC, an offset time zone, or a named time zone.
// The zero value is UTC.
type TimeZone struct {
	// id is the identifier, or empty for UTC.
	id string

	// primary is the primary identifier of a named time zone.
	primary string

	// offsetMinutes is the offset of an offset time zone.
	offsetMinutes int

	isOffset bool

	// zone has the rules of a named time zone.
	zone datetime.Zone
}

// UTC is the time zone UTC.
var UTC = TimeZone{}

// ID returns the identifier of z.
func (z TimeZone) ID() string {
	if z.id == "" {
		return "UTC"
	}
	return z.id
}

// IsOffset reports whether z is an offset time zone.
func (z TimeZone) IsOffset() bool {
	return z.isOffset
}

// hasTransitions reports whether z may have offset transitions.
func (z TimeZone) hasTransitions() bool {
	return z.zone != nil
}

// OffsetTimeZone returns the offset time zone of offsetMinutes, which must be in the
// interval from -1439 to 1439.
func OffsetTimeZone(offsetMinutes int) TimeZone {
	return TimeZone{
		id:            formatOffsetTimeZoneIdentifier(offsetMinutes, false),
		offsetMinutes: offsetMinutes,
		isOffset:      true,
	}
}

// SystemTimeZone returns the time zone tz of the host as a TimeZone, implementing
// SystemTimeZoneIdentifier. It reports false for a zone without a usable identifier, whose time
// zone [SystemOffsetTimeZone] gives.
func SystemTimeZone(tz datetime.TimeZone) (TimeZone, bool) {
	primary, z, ok := datetime.ZoneOf(tz)
	if ok && primary == "" {
		// A custom location's name need not describe its offset or transitions.
		return TimeZone{}, false
	}
	if !ok {
		id := datetime.ZoneName(tz)
		if strings.HasPrefix(id, "+") || strings.HasPrefix(id, "-") {
			if _, offset, isOffset, err := ParseTimeZoneIdentifier(nil, id); err == nil && isOffset {
				if offset == 0 {
					return UTC, true
				}
				return OffsetTimeZone(offset), true
			}
		}
		return TimeZone{}, false
	}
	if primary == "UTC" && z.OffsetSeconds(0) == 0 {
		// A custom location named UTC can still have offset transitions.
		_, before := z.Transition(0, false)
		_, after := z.Transition(-1, true)
		if !before && !after {
			return UTC, true
		}
	}
	return TimeZone{
		id:      primary,
		primary: primary,
		zone:    z,
	}, true
}

// SystemOffsetTimeZone returns the time zone of the host tz that has no usable identifier: the
// offset time zone of its offset at now, the current time value, or UTC if the offset is zero
// or out of the range of an offset time zone.
func SystemOffsetTimeZone(tz datetime.TimeZone, now float64) TimeZone {
	var m datetime.MinuteOffset
	var valid bool
	if _, z, ok := datetime.ZoneOf(tz); ok {
		m = z.OffsetSeconds(int64(math.Floor(now / 1000))).TruncateToMinutes()
		valid = true
	} else {
		o, _ := tz.Offset(now)
		m, valid = datetime.MinuteOffsetFromMilliseconds(o)
	}
	if !valid || m == 0 {
		return UTC
	}
	return OffsetTimeZone(m.Minutes())
}

// TimeZoneFromIdentifier returns the time zone of a parsed named or offset identifier.
func TimeZoneFromIdentifier(name string, offsetMinutes int, isOffset bool) (TimeZone, error) {
	if isOffset {
		return OffsetTimeZone(offsetMinutes), nil
	}
	if z, ok := GetAvailableNamedTimeZone(name); ok {
		return z, nil
	}
	return TimeZone{}, rangeErrorf("unknown time zone %s", name)
}

// GetAvailableNamedTimeZone looks up an available named time zone by identifier.
func GetAvailableNamedTimeZone(name string) (TimeZone, bool) {
	if strings.EqualFold(name, "UTC") {
		return UTC, true
	}
	id, primary, z, ok := datetime.LoadZone(name)
	if !ok {
		return TimeZone{}, false
	}
	return TimeZone{
		id:      id,
		primary: primary,
		zone:    z,
	}, true
}

// primaryID returns the primary identifier of a named time zone.
func (z TimeZone) primaryID() string {
	if z.id == "" {
		return "UTC"
	}
	return z.primary
}

// TimeZoneEquals implements TimeZoneEquals.
func TimeZoneEquals(a, b TimeZone) bool {
	if a.ID() == b.ID() {
		return true
	}
	if !a.isOffset && !b.isOffset {
		return a.primaryID() == b.primaryID()
	}
	return false
}

// IsDST reports whether the zone observes daylight saving time at Unix time sec.
func (z TimeZone) IsDST(sec int64) bool {
	return z.zone != nil && z.zone.IsDST(sec)
}

// OffsetNanosecondsFor implements GetOffsetNanosecondsFor.
func (z TimeZone) OffsetNanosecondsFor(epochNs Int128) int64 {
	if z.isOffset {
		return int64(z.offsetMinutes) * nsPerMinute
	}
	if z.zone == nil {
		return 0
	}
	sec, _ := epochNs.FloorDivInt64(NsPerSecond)
	s, _ := sec.Int64()
	return int64(z.zone.OffsetSeconds(s)) * NsPerSecond
}

// ISODateTimeFor implements GetISODateTimeFor.
func (z TimeZone) ISODateTimeFor(epochNs Int128) ISODateTime {
	return isoDateTimeFromEpochNanoseconds(epochNs.Add(I128(z.OffsetNanosecondsFor(epochNs))))
}

// possibleEpochNanoseconds implements GetPossibleEpochNanoseconds.
func (z TimeZone) possibleEpochNanoseconds(dt ISODateTime) ([]Int128, error) {
	var result []Int128
	if !z.hasTransitions() {
		balanced := BalanceISODateTime(dt.Date, int64(dt.Time.Hour), int64(dt.Time.Minute)-int64(z.offsetMinutes), int64(dt.Time.Second),
			int64(dt.Time.Millisecond), int64(dt.Time.Microsecond), int64(dt.Time.Nanosecond))
		if err := CheckISODaysRange(balanced.Date); err != nil {
			return nil, err
		}
		result = []Int128{balanced.UTCEpochNanoseconds()}
	} else {
		result = z.namedEpochNanoseconds(dt)
	}
	for _, ns := range result {
		if !IsValidEpochNanoseconds(ns) {
			return nil, rangeErrorf("date-time is out of range")
		}
	}
	return result, nil
}

// namedEpochNanoseconds implements GetNamedTimeZoneEpochNanoseconds.
func (z TimeZone) namedEpochNanoseconds(dt ISODateTime) []Int128 {
	ns := dt.UTCEpochNanoseconds()
	sec, _ := ns.FloorDivInt64(NsPerSecond)
	s, _ := sec.Int64()
	// Every offset is less than a day, so the offsets that can apply are the ones within a day
	// of the local time read as UTC.
	from, to := s-86400, s+86400
	offsets := []datetime.ExactOffsetSec{z.zone.OffsetSeconds(from)}
	for t := from; ; {
		next, ok := z.zone.Transition(t, true)
		if !ok || next > to {
			break
		}
		if off := z.zone.OffsetSeconds(next); !slices.Contains(offsets, off) {
			offsets = append(offsets, off)
		}
		t = next
	}
	var result []Int128
	for _, off := range offsets {
		cand := ns.Sub(Mul64(int64(off), NsPerSecond))
		if z.OffsetNanosecondsFor(cand) == int64(off)*NsPerSecond {
			result = append(result, cand)
		}
	}
	slices.SortFunc(result, Int128.Cmp)
	return slices.CompactFunc(result, func(a, b Int128) bool { return a.Cmp(b) == 0 })
}

// EpochNanosecondsFor implements GetEpochNanosecondsFor.
func (z TimeZone) EpochNanosecondsFor(dt ISODateTime, d Disambiguation) (Int128, error) {
	possible, err := z.possibleEpochNanoseconds(dt)
	if err != nil {
		return Int128{}, err
	}
	return z.disambiguatePossibleEpochNanoseconds(possible, dt, d)
}

// disambiguatePossibleEpochNanoseconds implements DisambiguatePossibleEpochNanoseconds.
func (z TimeZone) disambiguatePossibleEpochNanoseconds(possible []Int128, dt ISODateTime, d Disambiguation) (Int128, error) {
	n := len(possible)
	if n == 1 {
		return possible[0], nil
	}
	if n != 0 {
		switch d {
		case disambiguationEarlier, DisambiguationCompatible:
			return possible[0], nil
		case disambiguationLater:
			return possible[n-1], nil
		}
		return Int128{}, rangeErrorf("the local time is ambiguous")
	}
	if d == disambiguationReject {
		return Int128{}, rangeErrorf("the local time does not exist")
	}
	// Shifting by one gap can land in another. Each shift moves the
	// local time past the current gap in the requested direction.
	for len(possible) == 0 {
		_, delta, ok := z.gapTransition(dt)
		if !ok {
			return Int128{}, rangeErrorf("the local time does not exist")
		}
		if d == disambiguationEarlier {
			delta = -delta
		}
		dt = isoDateTimeFromEpochNanoseconds(dt.UTCEpochNanoseconds().Add(I128(delta)))
		var err error
		possible, err = z.possibleEpochNanoseconds(dt)
		if err != nil {
			return Int128{}, err
		}
	}
	if d == disambiguationEarlier {
		return possible[0], nil
	}
	return possible[len(possible)-1], nil
}

// StartOfDay implements GetStartOfDay.
func (z TimeZone) StartOfDay(d ISODate) (Int128, error) {
	dt := ISODateTime{
		Date: d,
	}
	possible, err := z.possibleEpochNanoseconds(dt)
	if err != nil {
		return Int128{}, err
	}
	if len(possible) > 0 {
		return possible[0], nil
	}
	t, _, ok := z.gapTransition(dt)
	if !ok {
		return Int128{}, rangeErrorf("the start of the day does not exist")
	}
	if !IsValidEpochNanoseconds(t) {
		return Int128{}, rangeErrorf("date-time is out of range")
	}
	return t, nil
}

// gapTransition returns the instant and size in nanoseconds of the gap containing dt.
func (z TimeZone) gapTransition(dt ISODateTime) (Int128, int64, bool) {
	// Transitions and offsets are whole seconds, so the fractional part of dt
	// cannot affect membership in the half-open interval of skipped times.
	sec, _ := dt.UTCEpochNanoseconds().FloorDivInt64(NsPerSecond)
	s, _ := sec.Int64()
	from := s - 86400
	before := z.zone.OffsetSeconds(from)
	for {
		tr, ok := z.zone.Transition(from, true)
		if !ok || tr > s+86400 {
			return Int128{}, 0, false
		}
		after := z.zone.OffsetSeconds(tr)
		if tr+int64(before) <= s && s < tr+int64(after) {
			return Mul64(tr, NsPerSecond), int64(after-before) * NsPerSecond, true
		}
		from, before = tr, after
	}
}

// Transition implements GetNamedTimeZoneNextTransition when next is true and
// GetNamedTimeZonePreviousTransition when it is false. It reports false for the null result.
func (z TimeZone) Transition(epochNs Int128, next bool) (Int128, bool) {
	if !z.hasTransitions() {
		return Int128{}, false
	}
	var s int64
	if next {
		sec, _ := epochNs.FloorDivInt64(NsPerSecond)
		s, _ = sec.Int64()
	} else {
		sec, r := epochNs.FloorDivInt64(NsPerSecond)
		if r != 0 {
			sec = sec.Add(I128(1))
		}
		s, _ = sec.Int64()
	}
	t, ok := z.zone.Transition(s, next)
	if !ok {
		return Int128{}, false
	}
	ns := Mul64(t, NsPerSecond)
	if !IsValidEpochNanoseconds(ns) {
		return Int128{}, false
	}
	return ns, true
}
