// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime_test

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

func TestExactOffsetSec(t *testing.T) {
	for _, tc := range []struct {
		sec      int
		wantOK   bool
		wantMins datetime.MinuteOffset
	}{
		{
			sec:      0,
			wantOK:   true,
			wantMins: 0,
		},
		{
			sec:      -59,
			wantOK:   true,
			wantMins: 0,
		},
		{
			sec:      -60,
			wantOK:   true,
			wantMins: -1,
		},
		{
			sec:      86369,
			wantOK:   true,
			wantMins: 1439,
		},
		{
			sec:      -86369,
			wantOK:   true,
			wantMins: -1439,
		},
		{
			sec:    86370,
			wantOK: false,
		},
		{
			sec:    -86370,
			wantOK: false,
		},
	} {
		got, ok := datetime.NewExactOffsetSec(tc.sec)
		if ok != tc.wantOK {
			t.Errorf("NewExactOffsetSec(%d) ok = %v, want %v", tc.sec, ok, tc.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if got.Seconds() != tc.sec {
			t.Errorf("NewExactOffsetSec(%d).Seconds() = %d", tc.sec, got.Seconds())
		}
		if mins := got.TruncateToMinutes(); mins != tc.wantMins {
			t.Errorf("NewExactOffsetSec(%d).TruncateToMinutes() = %d, want %d", tc.sec, mins, tc.wantMins)
		}
	}
}

func TestMinuteOffset(t *testing.T) {
	for _, tc := range []struct {
		sec     int
		wantOK  bool
		wantMin int
		wantGMT string
	}{
		{
			sec:     -59,
			wantOK:  true,
			wantMin: 0,
			wantGMT: "+0000",
		},
		{
			sec:     -60,
			wantOK:  true,
			wantMin: -1,
			wantGMT: "-0001",
		},
		{
			sec:     86399,
			wantOK:  true,
			wantMin: 1439,
			wantGMT: "+2359",
		},
		{
			sec:     -86399,
			wantOK:  true,
			wantMin: -1439,
			wantGMT: "-2359",
		},
		{
			sec:    86400,
			wantOK: false,
		},
		{
			sec:    -86400,
			wantOK: false,
		},
	} {
		got, ok := datetime.MinuteOffsetFromSeconds(tc.sec)
		if ok != tc.wantOK {
			t.Errorf("MinuteOffsetFromSeconds(%d) ok = %v, want %v", tc.sec, ok, tc.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if got.Minutes() != tc.wantMin {
			t.Errorf("MinuteOffsetFromSeconds(%d).Minutes() = %d, want %d", tc.sec, got.Minutes(), tc.wantMin)
		}
		if gmt := string(got.AppendGMT(nil)); gmt != tc.wantGMT {
			t.Errorf("MinuteOffset(%d).AppendGMT = %q, want %q", got, gmt, tc.wantGMT)
		}
	}

	for _, ms := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 86400000, -86400000} {
		if _, ok := datetime.MinuteOffsetFromMilliseconds(ms); ok {
			t.Errorf("MinuteOffsetFromMilliseconds(%v) ok = true, want false", ms)
		}
	}
	if got, ok := datetime.MinuteOffsetFromMilliseconds(-59999); !ok || got != 0 {
		t.Errorf("MinuteOffsetFromMilliseconds(-59999) = (%d, %v), want (0, true)", got, ok)
	}
	if got, ok := datetime.MinuteOffsetFromMillisecondsInt64(-60000); !ok || got != -1 {
		t.Errorf("MinuteOffsetFromMillisecondsInt64(-60000) = (%d, %v), want (-1, true)", got, ok)
	}
}
