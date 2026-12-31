package perf

import (
	"context"
	"fmt"
	stdurl "net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/platform/headless"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
)

const (
	perfCSSWidth  = 1440
	perfCSSHeight = 900
	perfDPR       = 2
	perfDevWidth  = perfCSSWidth * perfDPR
	perfDevHeight = perfCSSHeight * perfDPR
)

// buildWikiLikeHTML builds a deterministic, offline HTML document modeled after
// heavy encyclopedia/portal pages (such as vi.wikipedia.org/wiki/Trang_Chính):
// ~20,000px tall, position:fixed top bar, position:sticky sidebar, multi-column
// flex/grid cards, dense text paragraphs, and an active IntersectionObserver.
func buildWikiLikeHTML(sections int) string {
	var b strings.Builder
	b.Grow(sections * 600)
	b.WriteString(`<!DOCTYPE html><html lang="vi"><head><meta charset="utf-8"><style>
		* { box-sizing: border-box; }
		body { margin: 0; font-family: sans-serif; font-size: 14px; line-height: 1.5; background: #f8f9fa; color: #202122; }
		.fixed-header { position: fixed; top: 0; left: 0; right: 0; height: 50px; background: #ffffff; border-bottom: 1px solid #c8ccd1; padding: 10px 24px; z-index: 100; }
		.page-shell { display: flex; gap: 24px; padding: 66px 24px 40px 24px; max-width: 1400px; margin: 0 auto; }
		.sidebar { width: 220px; flex-shrink: 0; }
		.sticky-toc { position: sticky; top: 64px; background: #ffffff; border: 1px solid #c8ccd1; padding: 12px; }
		.main-col { flex: 1; min-width: 0; }
		.portal-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
		.card { background: #ffffff; border: 1px solid #c8ccd1; padding: 14px; margin-bottom: 16px; }
		.card h2 { margin: 0 0 8px 0; font-size: 16px; background: #cedff2; padding: 6px 10px; }
		.card p { margin: 0 0 8px 0; }
	</style></head><body>
	<header class="fixed-header">Wikipedia Portal Header — Fixed Overlay</header>
	<div id="sentinel" style="height:1px"></div>
	<div class="page-shell">
		<aside class="sidebar">
			<nav id="sticky-nav" class="sticky-toc">
				<strong>Mục lục</strong>
				<ul><li>Bài viết chọn lọc</li><li>Bạn có biết</li><li>Tin tức</li><li>Ngày này năm xưa</li></ul>
			</nav>
		</aside>
		<main class="main-col"><div class="portal-grid">`)
	for i := 0; i < sections; i++ {
		fmt.Fprintf(&b, `<section class="card" id="sec-%d"><h2>Chuyên mục #%d — Bách khoa toàn thư mở</h2>`+
			`<p>Đoạn văn mô phỏng nội dung bài viết dài với nhiều chữ có dấu tiếng Việt, liên kết nội bộ và bố cục lưới hai cột để kiểm tra hiệu năng cuộn trang thực tế.</p>`+
			`<p>Mỗi khối nội dung tạo ra nhiều glyph run và hộp văn bản nhằm đo chính xác tải rasterizer, tile cache LRU và chi phí cập nhật layout/style khi cuộn liên tục.</p></section>`, i, i)
	}
	b.WriteString(`</div></main></div><script>
		window.__ioCount = 0;
		var io = new IntersectionObserver(function(entries) {
			window.__ioCount += entries.length;
		});
		io.observe(document.getElementById('sentinel'));
		for (var i = 0; i < 8; i++) {
			var el = document.getElementById('sec-' + i);
			if (el) io.observe(el);
		}
	</script></body></html>`)
	return b.String()
}

type scrollHarness struct {
	tb    testing.TB
	sess  *engine.Session
	lyr   *frame.Layer
	bg    frame.Color
	sched *raster.Scheduler
	pool  *raster.Pool
	comp  *surface.Composer
	win   *headless.Window
	clk   *headless.ManualClock
	scale float32
	maxY  int32
	dir   int32

	fixedTranslates int
	fullRepaints    int
	axShifter       browser.AXShifter
}

func newScrollHarnessFromHTML(tb testing.TB, html string) *scrollHarness {
	tb.Helper()
	fonts, err := raster.NewFonts()
	if err != nil {
		tb.Fatalf("raster.NewFonts: %v", err)
	}
	rt, err := js.New(js.Options{})
	if err != nil {
		tb.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, perfCSSWidth,
		engine.WithViewportH(perfCSSHeight),
		engine.WithDevicePixelRatio(perfDPR),
		engine.WithMetrics(fonts),
		engine.WithJS(rt),
	)
	if err != nil {
		tb.Fatalf("engine.NewSession: %v", err)
	}
	return newScrollHarnessFromSession(tb, sess, fonts)
}

func newScrollHarnessFromSession(tb testing.TB, sess *engine.Session, fonts *raster.Fonts) *scrollHarness {
	tb.Helper()
	scale := float32(perfDPR)
	devSize := frame.Size{W: perfDevWidth, H: perfDevHeight}

	list, err := sess.PaintChecked(scale)
	if err != nil {
		tb.Fatalf("PaintChecked: %v", err)
	}
	dl := list.Build(1)
	extent, err := sess.DocumentLayerBounds(dl.Extent(), scale, devSize)
	if err != nil {
		tb.Fatalf("DocumentLayerBounds: %v", err)
	}
	budgetTiles, budgetBytes, err := engine.TileCacheBudget(extent)
	if err != nil {
		tb.Fatalf("TileCacheBudget: %v", err)
	}
	tilePool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
	lyr := frame.NewLayer(1, extent, budgetBytes, tilePool)
	lyr.SetContent(dl)

	atlas := raster.NewGlyphAtlas(4<<20, fonts)
	fn := raster.DefaultRaster(fonts, atlas)
	wp := raster.New(raster.DefaultWorkers(), 256, fn)
	wp.SetTextAssets(fonts, atlas)
	wp.Start(context.Background())

	comp := surface.NewComposer(devSize, frame.NewBitmapPool(devSize, 2))
	clk := headless.NewManualClock(time.Unix(1_700_000_000, 0))
	win := headless.New(headless.Config{
		Size:        devSize,
		Scale:       scale,
		VsyncPeriod: time.Hour,
		Clock:       clk,
		EventBuffer: 1,
		History:     headless.DefaultHistory,
	})

	sched := raster.NewScheduler(lyr, wp, frame.Viewport{Size: devSize}, scale, raster.Pref{})
	bg := sess.BackgroundColor()
	sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{lyr}, Background: bg})

	maxY := extent.H() - devSize.H
	if maxY < 0 {
		maxY = 0
	}
	h := &scrollHarness{
		tb:    tb,
		sess:  sess,
		lyr:   lyr,
		bg:    bg,
		sched: sched,
		pool:  wp,
		comp:  comp,
		win:   win,
		clk:   clk,
		scale: scale,
		maxY:  maxY,
		dir:   1,
	}
	tb.Cleanup(h.close)

	// Draw initial frame and wait for visible tiles to settle.
	h.step(0)
	h.drain(150 * time.Millisecond)
	return h
}

func (h *scrollHarness) close() {
	h.pool.Close()
	_ = h.win.Close()
	h.sess.Close()
}

func (h *scrollHarness) drain(limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		polled := false
		for {
			d, ok := h.pool.Poll()
			if !ok {
				break
			}
			_ = h.sched.HandleDone(d)
			polled = true
		}
		if !polled && h.sched.GridStats().PaintingBytes == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *scrollHarness) step(deltaY int32) {
	h.clk.Advance(16 * time.Millisecond)
	ev := surface.Event{Kind: surface.EvVsync, Delta: frame.Point{Y: deltaY}, At: h.clk.Now()}
	plan, needed := h.sched.BeginFrame(ev)
	h.sched.Submit(needed)
	if plan == nil {
		return
	}
	dmg := h.sched.ComposeInto(h.comp.Backing, h.comp, plan, needed)
	_ = h.win.Present(h.comp.Backing, dmg)

	vp := h.sched.Viewport()
	_ = h.axShifter.Shift(h.sess.AccessibilityTree(), h.sess.AccessibilityGeneration(), float32(vp.Offset.X)/h.scale, float32(vp.Offset.Y)/h.scale)
	h.sess.SyncViewportScroll(float64(vp.Offset.X)/float64(h.scale), float64(vp.Offset.Y)/float64(h.scale))

	if h.sess.HasViewportDependentPositioning() {
		curDL, _ := h.lyr.ContentSnapshot().(*paint.LayerDL)
		if curDL != nil && !h.sched.FixedOverlayActive(curDL) {
			sx, sy := h.sess.ViewportScroll()
			nextDL, dirty, translated := curDL.TranslateFixed(sx, sy)
			if translated && nextDL != curDL {
				h.fixedTranslates++
				h.sched.UpdateLayer(h.lyr, nextDL, dirty)
				h.sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{h.lyr}, Background: h.bg})
			} else if !translated {
				h.fullRepaints++
				if nl, err := h.sess.PaintChecked(h.scale); err == nil {
					ndl := nl.Build(1)
					h.sched.UpdateLayer(h.lyr, ndl, frame.Rect{})
					h.sched.SetPlan(frame.FramePlan{Serial: 1, Layers: []*frame.Layer{h.lyr}, Background: h.bg})
				}
			}
		}
	}
	_ = h.sess.PumpJS(perfCSSWidth)
}

func (h *scrollHarness) bounceStep(stepSize int32) {
	off := h.sched.Viewport().Offset.Y
	if off+stepSize*h.dir > h.maxY || off+stepSize*h.dir < 0 {
		h.dir = -h.dir
	}
	h.step(stepSize * h.dir)
}

// TestPerf_ScrollFixedStickyNoFullLayoutRebuild guards against regressing into
// full-document layout rebuilds during scroll when a page combines
// position:fixed, position:sticky, and an active IntersectionObserver.
func TestPerf_ScrollFixedStickyNoFullLayoutRebuild(t *testing.T) {
	h := newScrollHarnessFromHTML(t, buildWikiLikeHTML(140))

	if !h.sess.HasViewportDependentPositioning() {
		t.Fatal("fixture must exercise HasViewportDependentPositioning")
	}

	before := h.sess.WorkCounts()
	const frames = 120
	for i := 0; i < frames; i++ {
		h.bounceStep(120)
	}
	after := h.sess.WorkCounts()

	layoutDelta := after.LayoutBuilds - before.LayoutBuilds
	styleDelta := after.StyleResolves - before.StyleResolves
	if layoutDelta != 0 {
		t.Fatalf("scroll triggered %d full layout rebuilds over %d frames (want 0)", layoutDelta, frames)
	}
	if styleDelta != 0 {
		t.Fatalf("scroll triggered %d full style resolves over %d frames (want 0)", styleDelta, frames)
	}
}

// TestPerf_ScrollTileCacheNoThrashing guards against prefetch/cache-budget
// mismatch causing LRU ping-pong evictions at HiDPI (2880x1800, 64 MiB cache).
func TestPerf_ScrollTileCacheNoThrashing(t *testing.T) {
	// Remove fixed/sticky to isolate tile-cache LRU behavior from fixed-header tile invalidation.
	html := strings.ReplaceAll(buildWikiLikeHTML(140), "position: fixed;", "position: relative;")
	html = strings.ReplaceAll(html, "position: sticky;", "position: relative;")
	h := newScrollHarnessFromHTML(t, html)

	baseSt := h.sched.Stats()
	baseGS := h.sched.GridStats()

	const frames = 120
	for i := 0; i < frames; i++ {
		h.bounceStep(120)
		// Let worker pool keep pace realistically like 60fps vsync.
		h.drain(8 * time.Millisecond)
	}
	h.drain(100 * time.Millisecond)

	st := h.sched.Stats()
	gs := h.sched.GridStats()

	rasterized := st.Rasterized - baseSt.Rasterized
	reused := st.Reused - baseSt.Reused
	evictions := gs.Evictions - baseGS.Evictions
	deferred := st.Deferred - baseSt.Deferred

	totalLookups := rasterized + reused
	missPct := 0.0
	if totalLookups > 0 {
		missPct = float64(rasterized) / float64(totalLookups) * 100
	}
	t.Logf("120 frames @ 2880x1800 (64MiB): rasterized=%d reused=%d evictions=%d deferred=%d miss=%.2f%%",
		rasterized, reused, evictions, deferred, missPct)

	if deferred != 0 {
		t.Errorf("deferred=%d tiles during scroll (want 0); prefetch exceeded tile budget", deferred)
	}
	if missPct > 20.0 {
		t.Errorf("tile miss rate %.2f%% exceeds 20%% ceiling (rasterized=%d reused=%d evictions=%d)",
			missPct, rasterized, reused, evictions)
	}
	if evictions > int64(frames)*8 {
		t.Errorf("evictions=%d over %d frames (%.2f/frame) indicates LRU thrashing",
			evictions, frames, float64(evictions)/float64(frames))
	}
}

// TestPerf_ScrollStickyPositionAccuracy verifies that the O(sticky) in-place
// scroll update keeps sticky element geometry accurate when scrolling down and back up.
func TestPerf_ScrollStickyPositionAccuracy(t *testing.T) {
	h := newScrollHarnessFromHTML(t, buildWikiLikeHTML(60))

	readStickyTop := func() float64 {
		val, err := h.sess.EvaluateJS(`document.getElementById('sticky-nav').getBoundingClientRect().top`)
		if err != nil {
			t.Fatalf("EvaluateJS: %v", err)
		}
		var top float64
		if _, err := fmt.Sscanf(val, "%f", &top); err != nil {
			t.Fatalf("parse sticky top %q: %v", val, err)
		}
		return top
	}

	initialTop := readStickyTop()
	// Scroll down 600 CSS px (1200 dev px): sticky-nav (top: 64px) should clamp at ~64px.
	h.step(1200)
	scrolledTop := readStickyTop()
	if scrolledTop < 60 || scrolledTop > 68 {
		t.Fatalf("after scrolling down, sticky-nav viewport top = %.1f (want ~64)", scrolledTop)
	}
	// Scroll back to top: sticky-nav should return to its initial position.
	h.step(-1200)
	restoredTop := readStickyTop()
	if restoredTop < initialTop-1 || restoredTop > initialTop+1 {
		t.Fatalf("after scrolling back to top, sticky-nav top = %.1f (want %.1f)", restoredTop, initialTop)
	}
}

func TestPerf_FixedHeaderOverlayStaysPinnedWithoutGhost(t *testing.T) {
	html := `<!DOCTYPE html><html><head><style>body{margin:0}` +
		`#hdr{position:fixed;top:0;left:0;width:1440px;height:50px;background:#c80000}` +
		`#tall{height:8000px;background:#0040c8}</style></head><body>` +
		`<div id="hdr"></div><div id="tall"></div></body></html>`
	h := newScrollHarnessFromHTML(t, html)

	header := frame.RGB(200, 0, 0)
	content := frame.RGB(0, 64, 200)
	check := func(stage string) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if h.comp.Backing.At(100, 50) == header && h.comp.Backing.At(100, 150) == content {
				return
			}
			h.step(0)
			h.drain(20 * time.Millisecond)
		}
		if got := h.comp.Backing.At(100, 50); got != header {
			t.Errorf("%s: pixel inside fixed header = %v, want %v", stage, got, header)
		}
		if got := h.comp.Backing.At(100, 150); got != content {
			t.Errorf("%s: pixel below fixed header = %v, want %v", stage, got, content)
		}
	}
	check("initial")
	for i := 0; i < 5; i++ {
		h.step(360)
		h.drain(50 * time.Millisecond)
	}
	check("scrolled down")
	for i := 0; i < 5; i++ {
		h.step(-360)
		h.drain(50 * time.Millisecond)
	}
	check("scrolled back")
}

func BenchmarkScrollRealDoc_FixedStickyObserver(b *testing.B) {
	b.ReportAllocs()
	b.StopTimer()
	h := newScrollHarnessFromHTML(b, buildWikiLikeHTML(140))
	baseSt := h.sched.Stats()
	baseGS := h.sched.GridStats()
	baseWork := h.sess.WorkCounts()

	b.ResetTimer()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		h.bounceStep(120)
	}
	b.StopTimer()

	st := h.sched.Stats()
	gs := h.sched.GridStats()
	work := h.sess.WorkCounts()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/frame")
	b.ReportMetric(float64(st.Rasterized-baseSt.Rasterized)/float64(b.N), "tiles/frame")
	b.ReportMetric(float64(gs.Evictions-baseGS.Evictions)/float64(b.N), "evict/frame")
	b.ReportMetric(float64(work.LayoutBuilds-baseWork.LayoutBuilds), "layout_builds")
}

func BenchmarkScrollWarmOscillation(b *testing.B) {
	b.ReportAllocs()
	b.StopTimer()
	h := newScrollHarnessFromHTML(b, buildWikiLikeHTML(140))
	// Warm up a 2,400px reading window (well within 64 MiB cache).
	for i := 0; i < 20; i++ {
		h.step(120)
		h.drain(15 * time.Millisecond)
	}
	for i := 0; i < 20; i++ {
		h.step(-120)
		h.drain(15 * time.Millisecond)
	}
	baseSt := h.sched.Stats()
	baseGS := h.sched.GridStats()

	dir := int32(1)
	b.ResetTimer()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		off := h.sched.Viewport().Offset.Y
		if off >= 2400 {
			dir = -1
		} else if off <= 0 {
			dir = 1
		}
		h.step(120 * dir)
	}
	b.StopTimer()

	st := h.sched.Stats()
	gs := h.sched.GridStats()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/frame")
	b.ReportMetric(float64(st.Rasterized-baseSt.Rasterized)/float64(b.N), "tiles/frame")
	b.ReportMetric(float64(gs.Evictions-baseGS.Evictions)/float64(b.N), "evict/frame")
}

// BenchmarkLiveURLScroll benchmarks scrolling any live URL when GOOSIE_PERF_URL is set.
// Example:
//
//	GOOSIE_PERF_URL="https://vi.wikipedia.org/wiki/Trang_Ch%C3%ADnh" \
//	  go test -v -run='^$' -bench=BenchmarkLiveURLScroll -benchtime=120x -cpuprofile=/tmp/live.prof ./test/perf
func BenchmarkLiveURLScroll(b *testing.B) {
	rawURL := os.Getenv("GOOSIE_PERF_URL")
	if rawURL == "" {
		b.Skip("set GOOSIE_PERF_URL to benchmark a live URL")
	}
	b.ReportAllocs()
	b.StopTimer()

	fonts, err := raster.NewFonts()
	if err != nil {
		b.Fatalf("raster.NewFonts: %v", err)
	}
	client := net.DefaultClient()
	body, finalURL, err := fetchLiveHTML(client, rawURL)
	if err != nil {
		b.Fatalf("fetch %s: %v", rawURL, err)
	}
	rt, err := js.New(js.Options{URL: finalURL})
	if err != nil {
		b.Fatalf("js.New: %v", err)
	}
	resolve := func(base, ref string) string {
		bu, err := stdurl.Parse(base)
		if err != nil {
			return ref
		}
		ru, err := stdurl.Parse(ref)
		if err != nil {
			return ref
		}
		return bu.ResolveReference(ru).String()
	}
	fetchBytes := func(base, ref string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := client.Get(ctx, resolve(base, ref))
		if err != nil {
			return nil, err
		}
		return resp.Body, nil
	}
	fetchText := func(base, ref string) (string, error) {
		data, err := fetchBytes(base, ref)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	sess, err := engine.NewSession(body, nil, perfCSSWidth,
		engine.WithViewportH(perfCSSHeight),
		engine.WithDevicePixelRatio(perfDPR),
		engine.WithMetrics(fonts),
		engine.WithJS(rt),
		engine.WithLinkedCSS(finalURL, fetchText),
		engine.WithImages(finalURL, fetchBytes),
		engine.WithScripts(finalURL, fetchBytes),
	)
	if err != nil {
		b.Fatalf("engine.NewSession: %v", err)
	}
	h := newScrollHarnessFromSession(b, sess, fonts)
	baseSt := h.sched.Stats()
	baseGS := h.sched.GridStats()
	baseWork := h.sess.WorkCounts()

	b.ResetTimer()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		h.bounceStep(120)
	}
	b.StopTimer()

	st := h.sched.Stats()
	gs := h.sched.GridStats()
	work := h.sess.WorkCounts()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/frame")
	b.ReportMetric(float64(st.Rasterized-baseSt.Rasterized)/float64(b.N), "tiles/frame")
	b.ReportMetric(float64(gs.Evictions-baseGS.Evictions)/float64(b.N), "evict/frame")
	b.ReportMetric(float64(work.LayoutBuilds-baseWork.LayoutBuilds), "layout_builds")
}

func fetchLiveHTML(client net.HTTP, rawURL string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := client.Get(ctx, rawURL)
	if err != nil {
		return "", "", err
	}
	data := resp.Body
	if len(data) > engine.MaxDocumentBytes {
		data = data[:engine.MaxDocumentBytes]
	}
	finalURL := rawURL
	if resp.URL != "" {
		finalURL = resp.URL
	}
	return string(data), finalURL, nil
}
