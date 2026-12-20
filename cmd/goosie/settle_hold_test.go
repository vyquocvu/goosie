package main

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/surface"
)

func TestSteadySettleHoldIsWallClockNotFrames(t *testing.T) {
	f := &framePath{window: &stubWindow{events: make(chan surface.Event)}}
	d := newSteadyDriver(f, 8)
	now := time.Now()
	d.now = func() time.Time { return now }
	d.watchSettleHold(steadySettleHold)
	d.watchIdle(func() bool { return true })
	for i := 0; i < 40; i++ {
		d.mu.Lock()
		d.sent++
		d.mu.Unlock()
		if d.ready(now) {
			t.Fatalf("settled after %d idle frames without the %s hold", d.sent, steadySettleHold)
		}
	}
	now = now.Add(steadySettleHold)
	d.mu.Lock()
	d.sent++
	d.mu.Unlock()
	if !d.ready(now) {
		t.Fatalf("did not settle after %s of idle frames", steadySettleHold)
	}
}

func TestSteadySettleHoldRestartsWhenWorkArrives(t *testing.T) {
	f := &framePath{window: &stubWindow{events: make(chan surface.Event)}}
	d := newSteadyDriver(f, 8)
	now := time.Now()
	d.now = func() time.Time { return now }
	d.watchSettleHold(steadySettleHold)
	idle := true
	d.watchIdle(func() bool { return idle })
	for i := 0; i < 8; i++ {
		d.mu.Lock()
		d.sent++
		d.mu.Unlock()
		d.ready(now)
	}
	now = now.Add(steadySettleHold)
	idle = false
	if d.ready(now) {
		t.Fatal("settled on a frame that was not idle")
	}
	idle = true
	if d.ready(now) {
		t.Fatal("settled on the first idle frame after work restarted the hold")
	}
	now = now.Add(steadySettleHold)
	if !d.ready(now) {
		t.Fatal("did not settle once the restarted hold elapsed")
	}
}
