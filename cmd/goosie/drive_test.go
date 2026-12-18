package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/surface"
)

type stubWindow struct{ events chan surface.Event }

func (w *stubWindow) Events() <-chan surface.Event                         { return w.events }
func (w *stubWindow) Present(buf *frame.Bitmap, damage []frame.Rect) error { return nil }
func (w *stubWindow) SetCursor(surface.Cursor)                             {}
func (w *stubWindow) SetIME(bool)                                          {}
func (w *stubWindow) ScaleFactor() float32                                 { return 1 }
func (w *stubWindow) Close() error                                         { return nil }

func newTestDriver() *steadyDriver {
	f := &framePath{window: &stubWindow{events: make(chan surface.Event)}}
	return newSteadyDriver(f, 8)
}

func TestSteadyCeilingWaitsForProgress(t *testing.T) {
	d := newTestDriver()
	d.stallBudget = time.Hour
	d.watchIdle(func() bool { return false })
	done := int64(0)
	d.watchProgress(func() (int64, int64) { return done, 1 })
	started := time.Now()
	for i := 0; i < 1000; i++ {
		d.mu.Lock()
		d.sent++
		d.mu.Unlock()
		done++
		if d.ready(started) {
			t.Fatalf("ceiling fired at sent=%d while raster was progressing", d.sent)
		}
	}
}

func TestSteadyCeilingFiresOnStall(t *testing.T) {
	d := newTestDriver()
	d.stallBudget = time.Millisecond
	d.watchIdle(func() bool { return false })
	d.watchProgress(func() (int64, int64) { return 42, 1 })
	started := time.Now()
	for i := 0; i < 8; i++ {
		d.mu.Lock()
		d.sent++
		d.mu.Unlock()
		if d.ready(started) {
			t.Fatalf("floor not respected at sent=%d", d.sent)
		}
	}
	time.Sleep(5 * time.Millisecond)
	d.mu.Lock()
	d.sent = 1000000
	d.mu.Unlock()
	if !d.ready(started) {
		t.Fatal("stalled run with outstanding work did not exit past the stall budget")
	}
}

func TestSteadyIdleStillExits(t *testing.T) {
	d := newTestDriver()
	d.watchProgress(func() (int64, int64) { return 10, 0 })
	d.watchIdle(func() bool { return true })
	started := time.Now()
	exited := false
	for i := 0; i < 20; i++ {
		d.mu.Lock()
		d.sent++
		d.mu.Unlock()
		if d.ready(started) {
			exited = true
			break
		}
	}
	if !exited {
		t.Fatal("idle run did not exit")
	}
}

func TestSteadyVsyncHookRunsBeforeReadyAndRestartsSettling(t *testing.T) {
	win := &stubWindow{events: make(chan surface.Event)}
	d := newSteadyDriver(&framePath{window: win}, 8)
	d.watchIdle(func() bool { return true })
	d.watchProgress(func() (int64, int64) { return 0, 0 })

	var calls int32
	d.watchVsync(func() bool {
		n := atomic.AddInt32(&calls, 1)
		return n == 9
	})

	acked := make(chan struct{})
	go func() {
		for range d.out {
			acked <- struct{}{}
		}
	}()

	for i := 0; i < 9; i++ {
		win.events <- surface.Event{Kind: surface.EvVsync}
		<-acked
	}
	if got := atomic.LoadInt32(&calls); got != 9 {
		t.Fatalf("vsync hook ran %d time(s), want once per vsync (9)", got)
	}
	d.mu.Lock()
	settled, sent := d.settled, d.sent
	d.mu.Unlock()
	if settled != 1 {
		t.Fatalf("settle count = %d after the hook published work on frame %d, want 1: the change must restart the settle wait", settled, sent)
	}
	select {
	case <-d.done:
		t.Fatal("run settled on the vsync whose pump had just changed the page")
	default:
	}
	close(win.events)
}

func TestSteadyTileStableExitAfterDeadline(t *testing.T) {
	d := newTestDriver()
	d.watchIdle(func() bool { return false })
	d.watchProgress(func() (int64, int64) { return 10, 0 })
	d.mu.Lock()
	d.sent = 100
	d.lastProgressAt = time.Now().Add(-2 * time.Second)
	d.mu.Unlock()
	started := time.Now().Add(-d.deadline - time.Second)

	if d.ready(started) {
		t.Fatal("run exited before tiles were stable")
	}
	d.mu.Lock()
	d.lastMove = time.Now().Add(-2 * time.Second)
	d.mu.Unlock()
	if !d.ready(started) {
		t.Fatal("run did not exit on tile stability after the deadline")
	}
	if got := d.partialStopReason(); got != "" {
		t.Fatalf("tile-stable exit partial stop = %q, want settled", got)
	}
}

func TestSteadyCeilingIsEvidenceBased(t *testing.T) {
	for _, tc := range []struct {
		name     string
		idle     bool
		progress func(*steadyDriver) (int64, int64)
		hold     bool
		atCeil   bool
		freeze   int
		advance  time.Duration
		ticks    int
		wantStop string
	}{
		{
			name:     "tiles still rasterizing defer the ceiling",
			progress: func(d *steadyDriver) (int64, int64) { return int64(d.sent), 0 },
			ticks:    200,
		},
		{
			name:     "quiet window after the last tile lets the ceiling fire",
			progress: func(*steadyDriver) (int64, int64) { return 7, 0 },
			ticks:    80,
			wantStop: "frame-ceiling",
		},
		{
			name:     "settle hold completes before the ceiling",
			idle:     true,
			progress: func(*steadyDriver) (int64, int64) { return 7, 0 },
			hold:     true,
			atCeil:   true,
			freeze:   10,
			advance:  steadySettleHold,
			ticks:    11,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newTestDriver()
			now := time.Now()
			d.now = func() time.Time { return now }
			if tc.hold {
				d.watchSettleHold(steadySettleHold)
			}
			d.watchIdle(func() bool { return tc.idle })
			if tc.progress != nil {
				d.watchProgress(func() (int64, int64) { return tc.progress(d) })
			}
			if tc.atCeil {
				d.mu.Lock()
				d.sent = d.ceiling
				d.mu.Unlock()
			}
			for i := 0; i < tc.ticks; i++ {
				d.mu.Lock()
				d.sent++
				d.mu.Unlock()
				if i >= tc.freeze {
					now = now.Add(tc.advance)
				}
				if d.ready(now) {
					if got := d.partialStopReason(); got != tc.wantStop {
						t.Fatalf("stopped at frame %d with %q, want %q", d.sent, got, tc.wantStop)
					}
					return
				}
			}
			if tc.wantStop != "" {
				t.Fatalf("did not stop after %d frames, want %q", tc.ticks, tc.wantStop)
			}
		})
	}
}
