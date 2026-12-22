// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package temporal

import (
	"math"
	"strconv"
)

const digitPairs = "00010203040506070809" +
	"10111213141516171819" +
	"20212223242526272829" +
	"30313233343536373839" +
	"40414243444546474849" +
	"50515253545556575859" +
	"60616263646566676869" +
	"70717273747576777879" +
	"80818283848586878889" +
	"90919293949596979899"

func appendPad(b []byte, n int64, width int) []byte {
	var tmp [24]byte
	s := strconv.AppendInt(tmp[:0], n, 10)
	for i := len(s); i < width; i++ {
		b = append(b, '0')
	}
	return append(b, s...)
}

func append2(b []byte, n int) []byte {
	if n >= 0 && n < 100 {
		return append(b, digitPairs[2*n:2*n+2]...)
	}
	return appendPad(b, int64(n), 2)
}

func append3(b []byte, n int) []byte {
	return append2(append(b, byte('0'+n/100)), n%100)
}

func append4(b []byte, n int) []byte {
	return append2(append2(b, n/100), n%100)
}

func append6(b []byte, n int) []byte {
	return append4(append2(b, n/10000), n%10000)
}

func appendISOYear(b []byte, y int) []byte {
	if y >= 0 && y <= 9999 {
		return append4(b, y)
	}
	if y < 0 {
		b = append(b, '-')
		y = -y
	} else {
		b = append(b, '+')
	}
	if y < 1000000 {
		return append6(b, y)
	}
	return appendPad(b, int64(y), 6)
}

func appendFractionalSeconds(b []byte, subSecondNanoseconds int64, precision Precision) []byte {
	if precision == PrecisionAuto {
		if subSecondNanoseconds == 0 {
			return b
		}
	} else if precision == 0 {
		return b
	}
	var frac [9]byte
	hi := int(subSecondNanoseconds / 1000000)
	rem := int(subSecondNanoseconds % 1000000)
	f := append3(append3(append3(frac[:0], hi), rem/1000), rem%1000)
	end := int(precision)
	if precision == PrecisionAuto {
		end = 9
		for end > 0 && f[end-1] == '0' {
			end--
		}
	}
	b = append(b, '.')
	return append(b, f[:end]...)
}

func appendTimeString(b []byte, hour, minute, second int, subSecondNanoseconds int64, precision Precision, unseparated bool) []byte {
	b = append2(b, hour)
	if !unseparated {
		b = append(b, ':')
	}
	b = append2(b, minute)
	if precision == precisionMinute {
		return b
	}
	if !unseparated {
		b = append(b, ':')
	}
	b = append2(b, second)
	return appendFractionalSeconds(b, subSecondNanoseconds, precision)
}

func appendOffsetTimeZoneIdentifier(b []byte, offsetMinutes int, unseparated bool) []byte {
	if offsetMinutes < 0 {
		b = append(b, '-')
		offsetMinutes = -offsetMinutes
	} else {
		b = append(b, '+')
	}
	return appendTimeString(b, offsetMinutes/60, offsetMinutes%60, 0, 0, precisionMinute, unseparated)
}

// formatOffsetTimeZoneIdentifier implements FormatOffsetTimeZoneIdentifier.
func formatOffsetTimeZoneIdentifier(offsetMinutes int, unseparated bool) string {
	var buf [16]byte
	return string(appendOffsetTimeZoneIdentifier(buf[:0], offsetMinutes, unseparated))
}

func appendUTCOffsetNanoseconds(b []byte, offsetNs int64) []byte {
	if offsetNs < 0 {
		b = append(b, '-')
		offsetNs = -offsetNs
	} else {
		b = append(b, '+')
	}
	hour := offsetNs / nsPerHour
	minute := offsetNs / nsPerMinute % 60
	second := offsetNs / NsPerSecond % 60
	sub := offsetNs % NsPerSecond
	precision := PrecisionAuto
	if second == 0 && sub == 0 {
		precision = precisionMinute
	}
	return appendTimeString(b, int(hour), int(minute), int(second), sub, precision, false)
}

// FormatUTCOffsetNanoseconds implements FormatUTCOffsetNanoseconds.
func FormatUTCOffsetNanoseconds(offsetNs int64) string {
	var buf [32]byte
	return string(appendUTCOffsetNanoseconds(buf[:0], offsetNs))
}

func appendDateTimeUTCOffsetRounded(b []byte, offsetNs int64) []byte {
	offsetNs = roundNumberToIncrement(offsetNs, nsPerMinute, RoundHalfExpand)
	return appendOffsetTimeZoneIdentifier(b, int(offsetNs/nsPerMinute), false)
}

func appendCalendarAnnotation(b []byte, id string, show ShowCalendar) []byte {
	switch {
	case show == showCalendarNever:
		return b
	case show == ShowCalendarAuto && id == "iso8601":
		return b
	case show == showCalendarCritical:
		b = append(b, "[!u-ca="...)
	default:
		b = append(b, "[u-ca="...)
	}
	b = append(b, id...)
	return append(b, ']')
}

func appendISODate(b []byte, d ISODate) []byte {
	b = appendISOYear(b, d.Year)
	b = append(b, '-')
	b = append2(b, d.Month)
	b = append(b, '-')
	return append2(b, d.Day)
}

// TemporalDateToString implements TemporalDateToString.
func TemporalDateToString(d ISODate, calendar string, show ShowCalendar) string {
	var buf [64]byte
	b := appendISODate(buf[:0], d)
	return string(appendCalendarAnnotation(b, calendar, show))
}

// TimeRecordToString implements TimeRecordToString.
func TimeRecordToString(t Time, precision Precision) string {
	var buf [32]byte
	return string(appendTimeString(buf[:0], t.Hour, t.Minute, t.Second, int64(t.subSecondNanoseconds()), precision, false))
}

func appendISODateTime(b []byte, dt ISODateTime, calendar string, precision Precision, show ShowCalendar) []byte {
	b = appendISODate(b, dt.Date)
	b = append(b, 'T')
	b = appendTimeString(b, dt.Time.Hour, dt.Time.Minute, dt.Time.Second, int64(dt.Time.subSecondNanoseconds()), precision, false)
	return appendCalendarAnnotation(b, calendar, show)
}

// ISODateTimeToString implements ISODateTimeToString.
func ISODateTimeToString(dt ISODateTime, calendar string, precision Precision, show ShowCalendar) string {
	var buf [64]byte
	return string(appendISODateTime(buf[:0], dt, calendar, precision, show))
}

// TemporalYearMonthToString implements TemporalYearMonthToString.
func TemporalYearMonthToString(d ISODate, calendar string, show ShowCalendar) string {
	var buf [64]byte
	b := appendISOYear(buf[:0], d.Year)
	b = append(b, '-')
	b = append2(b, d.Month)
	if show == showCalendarAlways || show == showCalendarCritical || calendar != "iso8601" {
		b = append(b, '-')
		b = append2(b, d.Day)
	}
	return string(appendCalendarAnnotation(b, calendar, show))
}

// TemporalMonthDayToString implements TemporalMonthDayToString.
func TemporalMonthDayToString(d ISODate, calendar string, show ShowCalendar) string {
	var buf [64]byte
	b := buf[:0]
	if show == showCalendarAlways || show == showCalendarCritical || calendar != "iso8601" {
		b = appendISOYear(b, d.Year)
		b = append(b, '-')
	}
	b = append2(b, d.Month)
	b = append(b, '-')
	b = append2(b, d.Day)
	return string(appendCalendarAnnotation(b, calendar, show))
}

// TemporalInstantToString implements TemporalInstantToString. A nil tz stands for undefined.
func TemporalInstantToString(epochNs Int128, tz *TimeZone, precision Precision) string {
	out := UTC
	if tz != nil {
		out = *tz
	}
	dt := out.ISODateTimeFor(epochNs)
	var buf [64]byte
	b := appendISODateTime(buf[:0], dt, "iso8601", precision, showCalendarNever)
	if tz == nil {
		return string(append(b, 'Z'))
	}
	return string(appendDateTimeUTCOffsetRounded(b, out.OffsetNanosecondsFor(epochNs)))
}

// TemporalZonedDateTimeToString implements TemporalZonedDateTimeToString for an epochNs that
// is already rounded.
func TemporalZonedDateTimeToString(epochNs Int128, tz TimeZone, calendar string, precision Precision, showCalendar ShowCalendar, showTimeZone ShowTimeZone, showOffset bool) string {
	offsetNs := tz.OffsetNanosecondsFor(epochNs)
	dt := isoDateTimeFromEpochNanoseconds(epochNs.Add(I128(offsetNs)))
	var buf [64]byte
	b := appendISODateTime(buf[:0], dt, "iso8601", precision, showCalendarNever)
	if showOffset {
		b = appendDateTimeUTCOffsetRounded(b, offsetNs)
	}
	switch showTimeZone {
	case ShowTimeZoneAuto:
		b = append(b, '[')
		b = append(b, tz.ID()...)
		b = append(b, ']')
	case showTimeZoneCritical:
		b = append(b, "[!"...)
		b = append(b, tz.ID()...)
		b = append(b, ']')
	}
	return string(appendCalendarAnnotation(b, calendar, showCalendar))
}

// formatDecimal appends the integral Number f, f ≥ 0, in decimal without an exponent.
func formatDecimal(b []byte, f float64) []byte {
	if f < 1<<62 {
		return strconv.AppendInt(b, int64(f), 10)
	}
	if f >= 1<<126 {
		return strconv.AppendFloat(b, f, 'f', 0, 64)
	}
	return append(b, int128FromFloat(f).String()...)
}

// TemporalDurationToString implements TemporalDurationToString.
func TemporalDurationToString(d *Duration, precision Precision) string {
	var buf [64]byte
	b := buf[:0]
	if DurationSign(d) < 0 {
		b = append(b, '-')
	}
	b = append(b, 'P')
	if d.Years != 0 {
		b = append(formatDecimal(b, math.Abs(d.Years)), 'Y')
	}
	if d.Months != 0 {
		b = append(formatDecimal(b, math.Abs(d.Months)), 'M')
	}
	if d.Weeks != 0 {
		b = append(formatDecimal(b, math.Abs(d.Weeks)), 'W')
	}
	if d.Days != 0 {
		b = append(formatDecimal(b, math.Abs(d.Days)), 'D')
	}
	secs := timeDurationFromComponents(0, 0, d.Seconds, d.Milliseconds, d.Microseconds, d.Nanoseconds)
	showSecs := !secs.IsZero() || DefaultTemporalLargestUnit(d) >= UnitSecond || precision != PrecisionAuto
	if d.Hours != 0 || d.Minutes != 0 || showSecs {
		b = append(b, 'T')
		if d.Hours != 0 {
			b = append(formatDecimal(b, math.Abs(d.Hours)), 'H')
		}
		if d.Minutes != 0 {
			b = append(formatDecimal(b, math.Abs(d.Minutes)), 'M')
		}
		if showSecs {
			q, r := secs.abs().QuoRemInt64(NsPerSecond)
			if q64, ok := q.Int64(); ok {
				b = strconv.AppendInt(b, q64, 10)
			} else {
				b = append(b, q.String()...)
			}
			b = appendFractionalSeconds(b, r, precision)
			b = append(b, 'S')
		}
	}
	return string(b)
}
