// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime

import "math"

// ExactOffsetSec is a validated UTC offset in whole seconds.
// Valid values remain strictly below 24 hours after rounding to the nearest minute.
type ExactOffsetSec int

// MinuteOffset is a validated UTC offset in whole minutes, truncated toward zero from exact offsets.
// Negative sub-minute offsets normalize to zero.
type MinuteOffset int

const (
	// maxExactOffsetSec is the exclusive upper bound on the magnitude of an ExactOffsetSec.
	// Offsets at or above 23:59:30 round to 24:00 or more.
	maxExactOffsetSec = 24*60*60 - 30

	// maxMinuteOffset is the exclusive upper bound on the magnitude of a MinuteOffset.
	maxMinuteOffset = 24 * 60
)

// NewExactOffsetSec validates sec as a UTC offset in seconds.
func NewExactOffsetSec(sec int) (ExactOffsetSec, bool) {
	if sec <= -maxExactOffsetSec || sec >= maxExactOffsetSec {
		return 0, false
	}
	return ExactOffsetSec(sec), true
}

// Seconds returns the offset in seconds.
func (o ExactOffsetSec) Seconds() int {
	return int(o)
}

// Milliseconds returns the offset in milliseconds.
func (o ExactOffsetSec) Milliseconds() float64 {
	return float64(o) * msPerSecond
}

// TruncateToMinutes truncates o toward zero to whole minutes.
func (o ExactOffsetSec) TruncateToMinutes() MinuteOffset {
	return MinuteOffset(int(o) / 60)
}

// NewMinuteOffset validates minutes as a UTC offset in whole minutes.
func NewMinuteOffset(minutes int) (MinuteOffset, bool) {
	if minutes <= -maxMinuteOffset || minutes >= maxMinuteOffset {
		return 0, false
	}
	return MinuteOffset(minutes), true
}

// MinuteOffsetFromSeconds truncates sec toward zero to whole minutes and validates the result.
func MinuteOffsetFromSeconds(sec int) (MinuteOffset, bool) {
	return NewMinuteOffset(sec / 60)
}

// MinuteOffsetFromMilliseconds truncates ms toward zero to whole minutes and validates the result.
func MinuteOffsetFromMilliseconds(ms float64) (MinuteOffset, bool) {
	if !isFinite(ms) {
		return 0, false
	}
	m := math.Trunc(ms / msPerMinute)
	if m <= -maxMinuteOffset || m >= maxMinuteOffset {
		return 0, false
	}
	return MinuteOffset(int(m)), true
}

// MinuteOffsetFromMillisecondsInt64 truncates ms toward zero to whole minutes and validates the result.
func MinuteOffsetFromMillisecondsInt64(ms int64) (MinuteOffset, bool) {
	m := ms / msPerMinute
	if m <= -maxMinuteOffset || m >= maxMinuteOffset {
		return 0, false
	}
	return MinuteOffset(int32(m)), true
}

// Minutes returns the offset in whole minutes.
func (o MinuteOffset) Minutes() int {
	return int(o)
}

// Seconds returns the offset in seconds.
func (o MinuteOffset) Seconds() int {
	return int(o) * 60
}

// ExactOffsetSec returns o as an exact offset in seconds.
func (o MinuteOffset) ExactOffsetSec() ExactOffsetSec {
	return ExactOffsetSec(int(o) * 60)
}

// AppendGMT appends o formatted as +HHMM or -HHMM.
func (o MinuteOffset) AppendGMT(b []byte) []byte {
	return appendGMT(b, int(o), o < 0)
}

// appendGMTMilliseconds appends the signed HHMM offset for Date's TimeZoneString.
func appendGMTMilliseconds(b []byte, ms float64) []byte {
	minutes, _ := MinuteOffsetFromMilliseconds(ms)
	return appendGMT(b, minutes.Minutes(), ms < 0)
}

func appendGMT(b []byte, m int, negative bool) []byte {
	if !negative {
		b = append(b, '+')
	} else {
		b = append(b, '-')
		m = -m
	}
	if m < 100*60 {
		b = append2(b, m/60)
		return append2(b, m%60)
	}
	b = pad(b, float64(m/60), 2)
	return append2(b, m%60)
}
