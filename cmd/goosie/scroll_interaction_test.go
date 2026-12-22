package main

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/tabs"
)

func TestHorizontalAndDPRScrollSyncRoundTrip(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0;width:2000px;height:2000px">
		<div style="width:1800px;height:1800px;background:rgb(240,240,240)">
			<div style="margin:40px;width:200px;height:80px;background:rgb(30,90,180);color:#fff">Content</div>
		</div>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 600, engine.WithViewportH(400), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	const dpr = 2
	list, err := sess.PaintChecked(dpr)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	dl := list.Build(1)
	vpSize := frame.Size{W: 600 * dpr, H: 400 * dpr}
	extent, err := sess.DocumentLayerBounds(dl.Extent(), dpr, vpSize)
	if err != nil {
		t.Fatalf("DocumentLayerBounds: %v", err)
	}
	budgetTiles, budgetBytes, err := engine.TileCacheBudget(extent)
	if err != nil {
		t.Fatalf("TileCacheBudget: %v", err)
	}
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
	layer := frame.NewLayer(1, extent, budgetBytes, pool)
	layer.SetContent(dl)

	tm := tabs.NewManager(nil)
	tab := tm.NewTab()
	tab.SetSession(sess)
	tab.SetLayer(layer)

	sched := raster.NewScheduler(layer, nil, frame.Viewport{Size: vpSize}, dpr, raster.Pref{PrefetchRows: raster.PrefetchOff})
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}})

	f := &framePath{
		config: config{width: 600, height: 400, dpr: dpr},
		zoom:   1,
		tabMgr: tm,
		sched:  sched,
	}

	// Horizontal-only scroll by 240 device px (= 120 CSS px at DPR=2).
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: 240}})
	if !f.syncViewportScroll(tab) {
		t.Fatal("expected horizontal scroll to sync")
	}
	sx, sy := sess.ViewportScroll()
	if sx != 120 || sy != 0 {
		t.Fatalf("after horizontal scroll at DPR=2, CSS ViewportScroll = (%v,%v), want (120,0)", sx, sy)
	}
	if tab.ScrollX() != 240 {
		t.Fatalf("tab.ScrollX() = %d, want 240", tab.ScrollX())
	}

	// Diagonal scroll: X +60 dev (total 300 -> 150 CSS), Y +400 dev (total 400 -> 200 CSS).
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}})
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: 60, Y: 400}})
	f.syncViewportScroll(tab)
	sx, sy = sess.ViewportScroll()
	if sx != 150 || sy != 200 {
		t.Fatalf("after diagonal scroll at DPR=2, CSS ViewportScroll = (%v,%v), want (150,200)", sx, sy)
	}

	// Repaint after scroll must keep identical layer bounds (no negative extent drift or layer replacement).
	f.repaintTab(tab, frame.Rect{})
	if tab.Layer() != layer {
		t.Fatal("repaintTab discarded and recreated layer on scroll; tile cache thrashed")
	}
	if tab.Layer().Bounds != extent {
		t.Fatalf("layer bounds drifted after scroll repaint: got %v, want %v", tab.Layer().Bounds, extent)
	}

	// Round-trip horizontal back to 0 while Y stays 200 CSS (400 dev).
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}})
	sched.BeginFrame(surface.Event{Kind: surface.EvVsync, Delta: frame.Point{X: -300}})
	if !f.syncViewportScroll(tab) {
		t.Fatal("expected horizontal return to 0 to sync")
	}
	sx, sy = sess.ViewportScroll()
	if sx != 0 || sy != 200 {
		t.Fatalf("after returning X to 0, CSS ViewportScroll = (%v,%v), want (0,200)", sx, sy)
	}
}

func TestNestedScrollContainerWheelAndPreventDefault(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0;height:2000px">
		<div id="scroller" style="width:200px;height:100px;overflow:scroll">
			<div style="width:200px;height:500px">inner content</div>
		</div>
		<div id="blocker" style="width:200px;height:100px">blocked wheel</div>
		<script>
			document.getElementById('blocker').addEventListener('wheel', function(e) {
				e.preventDefault();
			});
		</script>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 600, engine.WithViewportH(400), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	dl := list.Build(1)
	vpSize := frame.Size{W: 600, H: 400}
	extent, _ := sess.DocumentLayerBounds(dl.Extent(), 1, vpSize)
	budgetTiles, budgetBytes, _ := engine.TileCacheBudget(extent)
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
	layer := frame.NewLayer(1, extent, budgetBytes, pool)
	layer.SetContent(dl)

	tm := tabs.NewManager(nil)
	tab := tm.NewTab()
	tab.SetSession(sess)
	tab.SetLayer(layer)

	sched := raster.NewScheduler(layer, nil, frame.Viewport{Size: vpSize}, 1, raster.Pref{PrefetchRows: raster.PrefetchOff})
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}})

	f := &framePath{
		config: config{width: 600, height: 400, dpr: 1},
		zoom:   1,
		tabMgr: tm,
		sched:  sched,
	}

	// Wheel over #scroller at (50, 50): inner container consumes delta=60, root does not move.
	consumed := f.handleContentScroll(surface.Event{
		Kind:  surface.EvScroll,
		Pos:   frame.Point{X: 50, Y: 50},
		Delta: frame.Point{Y: 60},
	})
	if !consumed {
		t.Fatal("expected wheel over nested scroll container to be consumed")
	}
	gotTop, err := sess.EvaluateJS(`document.getElementById('scroller').scrollTop`)
	if err != nil {
		t.Fatalf("eval scrollTop: %v", err)
	}
	if gotTop != "60" {
		t.Fatalf("nested scroller scrollTop = %q, want 60", gotTop)
	}
	if off := sched.Viewport().Offset; off.Y != 0 {
		t.Fatalf("root viewport moved to %v while nested scroller consumed wheel", off)
	}

	// Wheel over #blocker at (50, 150): preventDefault() cancels scrolling.
	consumed = f.handleContentScroll(surface.Event{
		Kind:  surface.EvScroll,
		Pos:   frame.Point{X: 50, Y: 150},
		Delta: frame.Point{Y: 80},
	})
	if !consumed {
		t.Fatal("expected wheel prevented by JS listener to be consumed")
	}
	if off := sched.Viewport().Offset; off.Y != 0 {
		t.Fatalf("root viewport moved to %v despite wheel preventDefault()", off)
	}
}

func TestArrowKeysScrollHorizontallyAndVertically(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0;width:2000px;height:2000px">
		<div style="width:1800px;height:1800px">wide and tall</div>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 600, engine.WithViewportH(400), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	list, _ := sess.PaintChecked(1)
	dl := list.Build(1)
	vpSize := frame.Size{W: 600, H: 400}
	extent, _ := sess.DocumentLayerBounds(dl.Extent(), 1, vpSize)
	budgetTiles, budgetBytes, _ := engine.TileCacheBudget(extent)
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
	layer := frame.NewLayer(1, extent, budgetBytes, pool)
	layer.SetContent(dl)

	tm := tabs.NewManager(nil)
	tab := tm.NewTab()
	tab.SetSession(sess)
	tab.SetLayer(layer)

	sched := raster.NewScheduler(layer, nil, frame.Viewport{Size: vpSize}, 1, raster.Pref{PrefetchRows: raster.PrefetchOff})
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{layer}})

	f := &framePath{
		config: config{width: 600, height: 400, dpr: 1},
		zoom:   1,
		tabMgr: tm,
		sched:  sched,
	}

	if !f.scrollContentArrow(tab, 0xF701) { // ArrowDown
		t.Fatal("ArrowDown did not scroll")
	}
	if !f.scrollContentArrow(tab, 0xF703) { // ArrowRight
		t.Fatal("ArrowRight did not scroll")
	}
	if off := sched.Viewport().Offset; off != (frame.Point{X: 40, Y: 40}) {
		t.Fatalf("after ArrowDown+ArrowRight, offset = %v, want (40,40)", off)
	}
	if !f.scrollContentArrow(tab, 0xF700) || !f.scrollContentArrow(tab, 0xF702) { // ArrowUp + ArrowLeft
		t.Fatal("ArrowUp/ArrowLeft did not scroll back")
	}
	if off := sched.Viewport().Offset; off != (frame.Point{}) {
		t.Fatalf("after ArrowUp+ArrowLeft, offset = %v, want (0,0)", off)
	}
}
