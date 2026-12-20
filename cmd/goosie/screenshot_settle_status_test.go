package main

import (
	"testing"
	"time"
)

func TestScreenshotPartialStopReasons(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*steadyDriver)
		start time.Duration
		want  string
	}{
		{"settled", func(d *steadyDriver) { d.settled = 1; d.settledFn = func() bool { return true } }, 0, ""},
		{"ceiling", func(d *steadyDriver) { d.sent = d.ceiling }, 0, "frame-ceiling"},
		{"deadline", func(d *steadyDriver) {}, time.Minute, "deadline"},
		{"raster stalled", func(d *steadyDriver) {
			d.progressFn = func() (int64, int64) { return 20, 1 }
			d.lastProgress = 20
			d.lastMove = time.Now().Add(-time.Minute)
		}, 0, "raster-stall"},
		{"settled at frame ceiling", func(d *steadyDriver) {
			d.sent = d.ceiling
			d.settled = 1
			d.settledFn = func() bool { return true }
		}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &steadyDriver{
				n: 8, sent: 8, ceiling: 64, deadline: 25 * time.Second, stallBudget: 5 * time.Second,
				settledFn: func() bool { return false },
			}
			tc.setup(d)
			if !d.ready(time.Now().Add(-tc.start)) {
				t.Fatal("driver did not stop")
			}
			if got := d.partialStopReason(); got != tc.want {
				t.Fatalf("partial reason = %q, want %q", got, tc.want)
			}
		})
	}
}
