// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime

import (
	"math"
	"time"

	"github.com/hajimehoshi/ekuma/internal/numconv"
)

// TimeZone is the time zone of local time.
type TimeZone interface {
	// Offset returns the offset from UTC in milliseconds at the finite time value t and the
	// abbreviation of the zone, which may be empty.
	Offset(t float64) (offset float64, name string)
}

// maxSeconds bounds the seconds handed to the time package. It is beyond the range of
// time values, so a clamped instant is never the one of a valid time value.
const maxSeconds = 1e13

// locationZone is a [TimeZone] from the time package.
type locationZone struct {
	loc *time.Location

	// wholeMinutes reports whether the offsets are truncated to whole minutes.
	wholeMinutes bool
}

// LocationZone returns the [TimeZone] of loc.
func LocationZone(loc *time.Location) TimeZone {
	z := locationZone{
		loc: loc,
	}
	// A zone without an identifier of the IANA time zone database stands for the offset time
	// zone of SystemTimeZoneIdentifier, whose offsets are whole minutes.
	z.wholeMinutes = primaryZoneID(ZoneName(z)) == ""
	if z.wholeMinutes {
		return z
	}
	// A fixed location with an unusable offset also needs a valid identifier
	// for its serialized zoned date-times.
	t := time.Unix(0, 0).In(loc)
	if _, off := t.Zone(); !isValidExactOffset(off) {
		if start, end := t.ZoneBounds(); start.IsZero() && end.IsZero() {
			z.loc = time.UTC
		}
	}
	return z
}

func isValidExactOffset(sec int) bool {
	_, ok := NewExactOffsetSec(sec)
	return ok
}

func (z locationZone) zoneAt(sec int64) (string, ExactOffsetSec) {
	name, off := time.Unix(sec, 0).In(z.loc).Zone()
	if z.wholeMinutes {
		m, ok := MinuteOffsetFromSeconds(off)
		if !ok {
			return "UTC", 0
		}
		return name, m.ExactOffsetSec()
	}
	exact, ok := NewExactOffsetSec(off)
	if !ok {
		return "UTC", 0
	}
	return name, exact
}

func (z locationZone) Offset(t float64) (float64, string) {
	sec := math.Floor(t / msPerSecond)
	sec = math.Max(-maxSeconds, math.Min(maxSeconds, sec))
	name, off := z.zoneAt(int64(sec))
	return off.Milliseconds(), name
}

// LocalTime implements LocalTime with tz as the system time zone.
func LocalTime(t float64, tz TimeZone) float64 {
	if !isFinite(t) {
		return t
	}
	off, _ := tz.Offset(t)
	return t + off
}

// UTC implements UTC with tz as the system time zone. A local time that is repeated
// is the earlier of its instants, and a local time that is skipped is interpreted
// with the offset before the transition.
func UTC(t float64, tz TimeZone) float64 {
	if !isFinite(t) {
		return math.NaN()
	}
	if math.Abs(t) > maxTime+msPerDay {
		off, _ := tz.Offset(t)
		if !isFinite(off) {
			return t
		}
		return t - off
	}
	// Only use Zone.Transition when tz itself implements Zone, so transitions come
	// from the same rule source as tz.Offset.
	z, _ := tz.(Zone)
	// Visit the periods in UTC order so the first match wins even when
	// the offsets at both ends of the search window are equal.
	s, _ := numconv.ExactInt64(math.Floor(t / msPerSecond))
	start, limit := s-86400, s+86400
	off, _ := tz.Offset(float64(start) * msPerSecond)
	// Use UTC if a custom TimeZone supplies no match or gap in the window.
	fallback := t
	var foundGap bool
	for {
		end := limit + 1
		if z == nil {
			end = nextOffsetChange(tz, start, limit, off)
		} else if tr, ok := z.Transition(start, true); ok && tr <= limit {
			end = tr
		}
		boundary := float64(end) * msPerSecond
		u := t - off
		if float64(start)*msPerSecond <= u && u < boundary {
			return u
		}
		if end > limit {
			return fallback
		}
		after, _ := tz.Offset(boundary)
		if !foundGap && boundary+off <= t && t < boundary+after {
			fallback = u
			foundGap = true
		}
		start, off = end, after
	}
}

// Without zone rules, sample the two-day window at hourly intervals.
// Two changes between consecutive samples can cancel each other out.
func nextOffsetChange(tz TimeZone, start, limit int64, off float64) int64 {
	for start < limit {
		end := min(start+3600, limit)
		after, _ := tz.Offset(float64(end) * msPerSecond)
		if after != off && isFinite(after) {
			return offsetChange(tz, start, end, off)
		}
		start = end
	}
	return limit + 1
}

// offsetChange narrows a pair of seconds with different offsets to
// consecutive seconds on opposite sides of a transition.
func offsetChange(tz TimeZone, lo, hi int64, off float64) int64 {
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if v, _ := tz.Offset(float64(mid) * msPerSecond); v == off {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}
