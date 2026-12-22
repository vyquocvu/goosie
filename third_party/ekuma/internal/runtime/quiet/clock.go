// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"time"
)

var maxSystemTime = time.Unix(8.64e12, 0)

var minSystemTime = time.Unix(-8.64e12, 0)

// ClampSystemTime returns t clamped to the range of time values.
func ClampSystemTime(t time.Time) time.Time {
	if t.After(maxSystemTime) {
		return maxSystemTime
	}
	if t.Before(minSystemTime) {
		return minSystemTime
	}
	return t
}

const (
	maxTimeMillis = 8.64e15

	// MaxClockSpanMillis is the millisecond span across the supported system clock range.
	MaxClockSpanMillis = 2 * maxTimeMillis
)

// NowEpochMilliseconds returns the current system time clamped to the range of time values,
// in milliseconds since the Unix epoch.
func NowEpochMilliseconds() float64 {
	ms := time.Now().UnixMilli()
	if ms > maxTimeMillis {
		return maxTimeMillis
	}
	if ms < -maxTimeMillis {
		return -maxTimeMillis
	}
	return float64(ms)
}

// systemUTCEpochMilliseconds is agent.SystemUTCEpochMilliseconds without a host clock. It
// reports false with one.
func (q Context) systemUTCEpochMilliseconds() (float64, bool) {
	if heap.SpaceHasHostClock(q.realm.Space) {
		return 0, false
	}
	return NowEpochMilliseconds(), true
}

func EpochMilliseconds(t time.Time) float64 {
	// UnixMilli rounds toward negative infinity, as the floor of the specification does.
	return float64(t.UnixMilli())
}
