package raster_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
)

func TestOverscrollDoesNotCreateDeadZone(t *testing.T) {
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, 16)
	layer := frame.NewLayer(1, frame.Rect4(0, 0, 1200, 1200), int64(16)*int64(frame.TileSize)*int64(frame.TileSize)*4, pool)
	vp := frame.Viewport{Size: frame.Size{W: 400, H: 400}}
	sched := raster.NewScheduler(layer, nil, vp, 1, raster.Pref{PrefetchRows: raster.PrefetchOff})
	plan := frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}}

	// Overscroll past top-left edge by -500px on both axes.
	sched.SetPlan(plan)
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: -500, Y: -500}})
	if got := sched.ScrollOffset(); got != (frame.Point{}) {
		t.Fatalf("after negative overscroll, raw ScrollOffset = %v, want (0,0)", got)
	}

	// Scrolling right/down by +40px must move immediately without unwinding -500px.
	sched.SetPlan(plan)
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: 40, Y: 40}})
	if got := sched.Viewport().Offset; got != (frame.Point{X: 40, Y: 40}) {
		t.Fatalf("after +40px scroll following overscroll, offset = %v, want (40,40)", got)
	}

	// Overscroll past bottom-right edge (max is 800,800).
	sched.SetPlan(plan)
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: 2000, Y: 2000}})
	if got := sched.ScrollOffset(); got != (frame.Point{X: 800, Y: 800}) {
		t.Fatalf("after positive overscroll, raw ScrollOffset = %v, want (800,800)", got)
	}

	// Scrolling back by -30px must move immediately to (770,770).
	sched.SetPlan(plan)
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: -30, Y: -30}})
	if got := sched.Viewport().Offset; got != (frame.Point{X: 770, Y: 770}) {
		t.Fatalf("after -30px scroll following bottom-right overscroll, offset = %v, want (770,770)", got)
	}
}
