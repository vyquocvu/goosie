package main

import (
	"context"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/raster"
)

func pacedTestDL(bounds frame.Rect, color frame.Color) *paint.LayerDL {
	l := paint.NewList(1)
	l.Append(paint.DisplayCmd{Kind: paint.CmdFill, Rect: bounds, Color: color})
	return l.Build(1)
}

func pacedTestLayer(bounds frame.Rect, color frame.Color) *frame.Layer {
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, 4)
	layer := frame.NewLayer(1, bounds, 1<<20, pool)
	layer.SetContent(pacedTestDL(bounds, color))
	return layer
}

func TestPacedDamageIgnoresAnIdenticalRepaint(t *testing.T) {
	bounds := frame.Rect4(10, 20, 110, 220)
	white := frame.RGB(255, 255, 255)
	layer := pacedTestLayer(bounds, frame.RGB(200, 0, 0))

	damage, changed := pacedDamage(layer.ContentSnapshot(), pacedTestDL(bounds, frame.RGB(200, 0, 0)), white, white)
	if changed {
		t.Fatal("an identical repaint was reported as a visual change")
	}
	if !damage.Empty() {
		t.Fatalf("identical repaint damage = %v, want none", damage)
	}
}

func TestPacedDamageReportsAChangedCommand(t *testing.T) {
	bounds := frame.Rect4(10, 20, 110, 220)
	white := frame.RGB(255, 255, 255)
	layer := pacedTestLayer(bounds, frame.RGB(200, 0, 0))

	damage, changed := pacedDamage(layer.ContentSnapshot(), pacedTestDL(bounds, frame.RGB(0, 0, 200)), white, white)
	if !changed {
		t.Fatal("a repainted command was not reported as a visual change")
	}
	if damage != bounds {
		t.Fatalf("changed command damage = %v, want %v", damage, bounds)
	}
}

func TestPacedDamageReportsABackgroundChange(t *testing.T) {
	bounds := frame.Rect4(10, 20, 110, 220)
	layer := pacedTestLayer(bounds, frame.RGB(200, 0, 0))

	damage, changed := pacedDamage(layer.ContentSnapshot(), pacedTestDL(bounds, frame.RGB(200, 0, 0)), frame.RGB(0, 0, 0), frame.RGB(255, 255, 255))
	if !changed {
		t.Fatal("a background change was not reported as a visual change")
	}
	if !damage.Empty() {
		t.Fatalf("background-only change damage = %v, want none", damage)
	}
}

func TestPacedPumpGoesQuietWhileAnInvisibleAnimationTicks(t *testing.T) {
	html := `<!doctype html><html><head><style>
		@keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
		#a { display: none; width: 120px; height: 80px; background: rgb(200,0,0); animation: spin 1s infinite; }
	</style></head><body style="margin:0"><div id="a"></div><p>content</p></body></html>`
	sess, err := engine.NewSession(html, nil, 600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	pool := raster.New(1, 4, func(raster.Job) error { return nil })
	pool.Start(context.Background())
	t.Cleanup(func() { _ = pool.Close() })
	sched := raster.NewScheduler(nil, pool, frame.Viewport{Size: frame.Size{W: 600, H: 400}}, 1, raster.Pref{})
	f := &framePath{sched: sched, pool: pool, pacedSession: sess, zoom: 1}
	f.config = config{width: 600, height: 400, dpr: 1}
	if !sess.AnimationsActive() {
		t.Fatal("the test page did not start its infinite animation")
	}

	for i := 0; i < 20; i++ {
		if f.pumpPaced() {
			continue
		}
		return
	}
	t.Fatal("the pump never went quiet while the animation was still ticking")
}
