package main

import (
	"context"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/platform/headless"
	"github.com/vyquocvu/goosie/internal/surface"
)

func TestWheelProjectsAccessibilityByFirstScrolledFrame(t *testing.T) {
	f := newNavTestPath(t)
	f.config.backend = "headless"
	f.config.dpr, f.config.width, f.config.height = 1, 256, 256
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, 8)
	f.composer = surface.NewComposer(f.devSize(), pool)
	sess, err := engine.NewSession(`<!doctype html><div style="height:210px"></div><a id="target" href="/next">Next</a><div style="height:1000px"></div>`, nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	tab := f.tabMgr.Active()
	tab.SetSession(sess)
	layer := frame.NewLayer(2, frame.Rect4(0, 0, 256, 1024), 0, pool)
	tab.SetLayer(layer)
	f.sched.SetPlan(frame.FramePlan{Serial: 2, Layers: []*frame.Layer{layer}})

	if err := f.openWindow(); err != nil {
		t.Fatal(err)
	}
	win := f.window.(*headless.Window)
	t.Cleanup(func() { _ = win.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.loop.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	wait := func(y int32, after int64) {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			if f.sched.Viewport().Offset.Y == y && f.loop.Stats().Presents > after {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("scroll %d did not present: %+v", y, f.loop.Stats())
	}
	wait(0, 0)
	start, ok := findAXNode(win.AccessibilityTree(), "target")
	if !ok {
		t.Fatal("missing initial accessible link")
	}
	for _, step := range []struct{ delta, offset int32 }{{110, 110}, {999, 768}, {-1109, 0}} {
		before := f.loop.Stats().Presents
		if err := win.Inject(surface.Event{Kind: surface.EvScroll, Delta: frame.Point{Y: step.delta}, Pos: frame.Point{X: 32, Y: 90}}); err != nil {
			t.Fatal(err)
		}
		wait(step.offset, before)
		got, ok := findAXNode(win.AccessibilityTree(), "target")
		want := start.Y0 - float32(step.offset)
		if !ok || got.Y0 != want {
			t.Fatalf("AX link after presenting scroll %d: Y=%v, want %v", step.offset, got.Y0, want)
		}
	}
}
