package main

import (
	"fmt"
	"math"
	"os"
	"time"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/tabs"
)

func (f *framePath) contentWidth() int {
	f.sizeMu.RLock()
	defer f.sizeMu.RUnlock()
	return f.config.width
}

func (f *framePath) contentHeight() int {
	f.sizeMu.RLock()
	defer f.sizeMu.RUnlock()
	return f.config.height
}

func (f *framePath) devSize() frame.Size {
	f.sizeMu.RLock()
	defer f.sizeMu.RUnlock()
	return f.config.devSize()
}

func (f *framePath) documentViewport() frame.Size {
	if f.sched != nil {
		if size := f.sched.Viewport().Size; !size.Empty() {
			return size
		}
	}
	return f.devSize()
}

func (f *framePath) setContentSize(w, h int) {
	f.sizeMu.Lock()
	f.config.width = w
	f.config.height = h
	f.sizeMu.Unlock()
}

func (f *framePath) handleResize(contentW, contentH int) {
	tab := f.tabMgr.Active()
	browser.ExecuteHandleResize(browser.HandleResizeDeps{
		SetContentSize: func() { f.setContentSize(contentW, contentH) },
		HasScheduler:   f.sched != nil,
		ResizeViewport: func() {
			vp := f.sched.Viewport()
			vp.Size = f.devSize()
			f.sched.SetViewport(vp)
		},
		HasTabSession: func() bool { return tab != nil && tab.Session() != nil },
		Preset:        f.emulationPreset,
		ContentW:      contentW,
		ContentH:      contentH,
		SetViewportSize: func(w, h float32) {
			tab.Session().SetViewportSize(w, h)
		},
		Reflow: func(w float32) error {
			return tab.Session().Reflow(w)
		},
		ReportReflowError: func(err error) {
			fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
		},
		SetDevicePixelRatio: func() {
			tab.Session().SetDevicePixelRatio(f.effectiveScale())
		},
		SetPointerCapabilities: func(canHover, finePointer bool) {
			tab.Session().SetPointerCapabilities(canHover, finePointer)
		},
		FireResizeEvent: func() { tab.Session().FireResizeEvent() },
		Repaint:         func() { f.repaintTab(tab, frame.Rect{}) },
	})
}

func (f *framePath) syncViewportScroll(tab *tabs.Tab) bool {
	f.scrollMu.Lock()
	defer f.scrollMu.Unlock()
	return f.syncViewportScrollLocked(tab)
}

func (f *framePath) scrollScale() float64 {
	s := float64(f.effectiveScale())
	if s <= 0 {
		return 1
	}
	return s
}

func (f *framePath) syncSessionScroll(sess *engine.Session, offset frame.Point) {
	if sess == nil {
		return
	}
	scale := f.scrollScale()
	sess.SyncViewportScroll(float64(offset.X)/scale, float64(offset.Y)/scale)
}

func (f *framePath) cssScrollToDev(x, y float64) frame.Point {
	scale := f.scrollScale()
	return frame.Point{
		X: int32(math.Round(x * scale)),
		Y: int32(math.Round(y * scale)),
	}
}

func (f *framePath) syncViewportScrollLocked(tab *tabs.Tab) bool {
	if f.sched == nil || tab == nil || tab.Session() == nil || f.tabMgr == nil {
		return false
	}
	if f.tabMgr.Active() != tab {
		return false
	}
	vp := f.sched.Viewport()
	tabX, tabY := tab.ScrollX(), tab.ScrollY()
	raw := f.sched.ScrollOffset()
	decision := browser.DecideSyncViewport(tabX, tabY, vp.Offset.X, vp.Offset.Y, raw.X, raw.Y, f.lastSyncedScrollX, f.lastSyncedScrollY)
	return browser.ExecuteSyncViewportScroll(decision, vp.Offset.X, vp.Offset.Y, browser.SyncViewportDeps{
		SetLastSynced: func(x, y int32) {
			f.lastSyncedScrollX = x
			f.lastSyncedScrollY = y
		},
		PushTabToViewport: func() {
			vp.Offset.X = tabX
			vp.Offset.Y = tabY
			f.sched.SetViewport(vp)
			f.syncSessionScroll(tab.Session(), frame.Point{X: tabX, Y: tabY})
			f.lastSyncedScrollX = tabX
			f.lastSyncedScrollY = tabY
		},
		PullViewportToTab: func() {
			tab.SetScrollX(vp.Offset.X)
			tab.SetScrollY(vp.Offset.Y)
			f.sched.SetViewport(vp)
			f.syncSessionScroll(tab.Session(), vp.Offset)
			f.lastSyncedScrollX = vp.Offset.X
			f.lastSyncedScrollY = vp.Offset.Y
		},
	})
}

func (f *framePath) pumpJS() bool {
	var tab *tabs.Tab
	var sess *engine.Session
	sessOf := func() *engine.Session {
		if sess == nil {
			sess = tab.Session()
		}
		return sess
	}
	return browser.ExecutePumpJS(browser.PumpJSDeps{
		HasTabMgr: f.tabMgr != nil,
		PumpPaced: func() bool { return f.pumpPaced() },
		LockScrollSync: func() bool {
			f.scrollMu.Lock()
			defer f.scrollMu.Unlock()
			tab = f.tabMgr.Active()
			if tab != nil {
				return f.syncViewportScrollLocked(tab)
			}
			return false
		},
		HasTabSession: func() bool { return tab != nil && tab.Session() != nil },
		HasViewportDependentPositioning: func() bool {
			return tab.Session().HasViewportDependentPositioning()
		},
		FocusedBefore: func() any { return sessOf().Focused() },
		FlushWindowContexts: func() bool {
			if f.windowContexts != nil {
				return f.windowContexts.flushAll()
			}
			return false
		},
		PumpJS: func() bool { return sessOf().PumpJS(float32(f.contentWidth())) },
		KickDeferredImages: func() {
			f.kickDeferredImages(tab, sessOf())
		},
		FocusChanged: func(before any) bool { return sessOf().Focused() != before },
		SyncContentFocus: func() {
			f.syncContentFocus(tab)
		},
		ServiceFilePicker: func() bool { return f.serviceFilePicker(tab) },
		DrainNavigation:   func() bool { return f.drainSessionNavigation(tab) },
		HasScriptTimeout:  func() bool { return sessOf().HasScriptTimeout() },
		InstallUnresponsivePrompt: func() bool {
			tab.Nav.Mu.Lock()
			serial := tab.Nav.Serial
			tab.Nav.Mu.Unlock()
			return f.installUnresponsivePrompt(tab, tab.URL(), sessOf().ScriptTimeoutCount(), serial, sessOf())
		},
		Repaint:       func() { f.repaintTab(tab, frame.Rect{}) },
		RepaintScroll: func() bool { return f.scrollFixedTab(tab) },
	})
}

func (f *framePath) kickDeferredImages(tab *tabs.Tab, sess *engine.Session) {
	var tabID uint64
	var serial uint64
	browser.ExecuteKickDeferredImages(browser.DeferredKickDeps{
		CanKick: func() bool {
			return tab != nil && sess != nil && f.imgResults != nil && sess.DeferredImagesPending() != 0
		},
		Claim: func() bool { return f.deferredImgLoading.CompareAndSwap(false, true) },
		Snapshot: func() {
			tabID = tab.ID()
			tab.Nav.Mu.Lock()
			serial = tab.Nav.Serial
			tab.Nav.Mu.Unlock()
		},
		AddWG:   func() { f.deferredAssetWG.Add(1) },
		Done:    f.deferredAssetWG.Done,
		Release: func() { f.deferredImgLoading.Store(false) },
		Load: func(report func(loaded int)) {
			sess.LoadDeferredImages(report)
		},
		Report: func(_ int) {
			f.imgResults <- imgResult{tabID: tabID, serial: serial, session: sess}
		},
	})
}

func (f *framePath) pendingReveal() (time.Duration, bool) {
	sess := f.pacedSession
	if f.tabMgr != nil {
		if tab := f.tabMgr.Active(); tab != nil {
			sess = tab.Session()
		} else {
			sess = nil
		}
	}
	if sess == nil {
		return 0, false
	}
	if sess.DeferredImagesPending() > 0 || f.deferredImgLoading.Load() {
		return 0, true
	}
	return sess.PendingLoadTimerDelay()
}

func (f *framePath) pumpPaced() bool {
	sess := f.pacedSession
	return browser.ExecutePumpPaced(sess != nil, func() bool {
		return sess.PumpJS(float32(f.contentWidth()))
	}, func() bool {
		return f.repaintPaced(sess)
	})
}

func pacedDamage(previous frame.Content, next *paint.LayerDL, bg, pacedBG frame.Color) (frame.Rect, bool) {
	damage := paint.ContentDamage(previous, next)
	return damage, browser.PacedDamageChanged(damage.Empty(), bg != pacedBG)
}

func (f *framePath) repaintPaced(sess *engine.Session) bool {
	scale := f.effectiveScale()
	painted, ok := browser.PaintBoundBudget(browser.PaintBoundsDeps{
		Paint: func() (any, error) { return sess.PaintChecked(scale) },
		BuildLayer: func(listAny any) any {
			return listAny.(*paint.List).Build(1)
		},
		ExtentOf: func(dlAny any) frame.Rect { return dlAny.(*paint.LayerDL).Extent() },
		Bounds: func(paintedRect frame.Rect) (frame.Rect, error) {
			return sess.DocumentLayerBounds(paintedRect, scale, f.documentViewport())
		},
		Budget:       engine.TileCacheBudget,
		ReportPaint:  func(err error) { fmt.Fprintln(os.Stderr, "goosie: paint:", err) },
		ReportBounds: func(err error) { fmt.Fprintln(os.Stderr, "goosie: bounds:", err) },
		ReportBudget: func(err error) { fmt.Fprintln(os.Stderr, "goosie: budget:", err) },
	})
	if !ok {
		return false
	}
	dl := painted.LayerDL.(*paint.LayerDL)
	extent := painted.Extent
	budgetTiles, budgetBytes := painted.BudgetTiles, painted.BudgetBytes
	bg := sess.BackgroundColor()
	lyr := f.layer
	return browser.ExecuteRepaintPacedTail(browser.RepaintPacedTailDeps{
		CanReuse:  lyr != nil && lyr.Bounds == extent && lyr.Grid.Budget() == budgetBytes,
		BgChanged: bg != f.pacedBG,
		ComputeDamage: func() (frame.Rect, bool) {
			damage := paint.ContentDamage(lyr.ContentSnapshot(), dl)
			return damage, browser.PacedDamageChanged(damage.Empty(), bg != f.pacedBG)
		},
		UpdateLayer: func(damage frame.Rect) {
			f.sched.UpdateLayer(lyr, dl, damage)
		},
		SetPacedBG: func() { f.pacedBG = bg },
		PublishPlanReuse: func() {
			f.sched.SetPlan(frame.FramePlan{
				Serial:     1,
				Layers:     []*frame.Layer{lyr},
				Background: bg,
			})
		},
		CreateLayer: func() *frame.Layer {
			pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
			layer := frame.NewLayer(1, extent, budgetBytes, pool)
			layer.SetContent(dl)
			return layer
		},
		SetLayerAndBG: func(layer *frame.Layer) {
			f.layer = layer
			f.pacedBG = bg
		},
		PublishPlanNew: func(layer *frame.Layer) {
			f.sched.SetPlan(frame.FramePlan{
				Serial:     1,
				Layers:     []*frame.Layer{layer},
				Background: bg,
			})
		},
	})

}

func (f *framePath) selectionDamage(tab *tabs.Tab, oldR frame.Rect, oldOK bool) frame.Rect {
	scale := float32(f.config.dpr) * float32(f.zoom)
	newR, newOK := tab.Session().SelectionBounds()
	return browser.SelectionDamageRect(oldR, oldOK, newR, newOK, scale)
}

func (f *framePath) scrollFixedTab(tab *tabs.Tab) bool {
	if tab == nil || f.sched == nil || f.tabMgr == nil {
		return false
	}
	sess := tab.Session()
	lyr := tab.Layer()
	if sess == nil || lyr == nil {
		return false
	}
	curDL, ok := lyr.ContentSnapshot().(*paint.LayerDL)
	if !ok || curDL == nil {
		return false
	}
	if f.sched.FixedOverlayActive(curDL) {
		return true
	}
	sx, sy := sess.ViewportScroll()
	nextDL, dirty, translated := curDL.TranslateFixed(sx, sy)
	if !translated {
		return false
	}
	if nextDL == curDL {
		return true
	}
	if f.tabMgr.Active() == tab {
		f.sched.UpdateLayer(lyr, nextDL, dirty)
		f.sched.SetPlan(frame.FramePlan{
			Serial:     tab.Nav.Serial,
			Layers:     []*frame.Layer{lyr},
			Background: tab.BGColor(),
		})
	} else {
		lyr.SetContent(nextDL)
		if !f.sched.FixedOverlayActive(nextDL) {
			lyr.InvalidateRect(dirty)
		}
	}
	return true
}

func (f *framePath) repaintTab(tab *tabs.Tab, dirty frame.Rect) {
	effectiveDPR := browser.EffectiveDPR(float32(f.config.dpr), float32(f.zoom), f.emulationPreset)
	painted, ok := browser.PaintBoundBudget(browser.PaintBoundsDeps{
		Paint: func() (any, error) { return tab.Session().PaintChecked(effectiveDPR) },
		BuildLayer: func(listAny any) any {
			return listAny.(*paint.List).Build(1)
		},
		ExtentOf: func(dlAny any) frame.Rect { return dlAny.(*paint.LayerDL).Extent() },
		Bounds: func(paintedRect frame.Rect) (frame.Rect, error) {
			return tab.Session().DocumentLayerBounds(paintedRect, effectiveDPR, f.documentViewport())
		},
		Budget:       engine.TileCacheBudget,
		ReportPaint:  func(err error) { fmt.Fprintln(os.Stderr, "goosie: paint:", err) },
		ReportBounds: func(err error) { fmt.Fprintln(os.Stderr, "goosie: bounds:", err) },
		ReportBudget: func(err error) { fmt.Fprintln(os.Stderr, "goosie: budget:", err) },
	})
	if !ok {
		return
	}
	dl := painted.LayerDL.(*paint.LayerDL)
	extent := painted.Extent
	budgetTiles, budgetBytes := painted.BudgetTiles, painted.BudgetBytes

	bg := tab.Session().BackgroundColor()
	previousBG := tab.BGColor()
	tab.SetBGColor(bg)

	lyr := tab.Layer()
	browser.ExecuteRepaintTabTail(browser.RepaintTailDeps{
		CanReuse:  lyr != nil && lyr.Bounds == extent && lyr.Grid.Budget() == budgetBytes,
		IsActive:  f.tabMgr.Active() == tab,
		BgChanged: bg != previousBG,
		UpdateLayerActive: func() {
			f.sched.UpdateLayer(lyr, dl, dirty)
		},
		RepublishPlan: func() {
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{lyr},
				Background: bg,
			})
		},
		SetContentInactive: func() {
			if dirty.Empty() {
				dirty = paint.ContentDamage(lyr.ContentSnapshot(), dl)
			}
			lyr.SetContent(dl)
			lyr.InvalidateRect(dirty)
		},
		CreateLayer: func() *frame.Layer {
			pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
			layer := frame.NewLayer(1, extent, budgetBytes, pool)
			layer.SetContent(dl)
			return layer
		},
		SetLayer: func(layer *frame.Layer) { tab.SetLayer(layer) },
		PublishPlan: func(layer *frame.Layer) {
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{layer},
				Background: bg,
			})
		},
		Publish: func() { f.publishAccessibility() },
	})

}

type accessibilityFrameScheduler struct {
	*raster.Scheduler
	path *framePath
}

func (s *accessibilityFrameScheduler) BeginFrame(ev surface.Event) (*frame.FramePlan, []frame.TileCoord) {
	f := s.path
	if ev.Delta == (frame.Point{}) || f.tabMgr == nil {
		return s.Scheduler.BeginFrame(ev)
	}
	previous := s.Viewport().Offset
	plan, needed := s.Scheduler.BeginFrame(ev)
	if plan == nil || plan.Viewport.Offset == previous || len(plan.Layers) == 0 {
		return plan, needed
	}
	aw, ok := f.window.(surface.AccessibilityWindow)
	tab := f.tabMgr.Active()
	if ok && tab != nil && tab.Layer() == plan.Layers[0] {
		if sess := tab.Session(); sess != nil {
			f.publishAccessibilityAt(aw, sess, plan.Viewport.Offset)
		}
	}
	return plan, needed
}

func (f *framePath) publishAccessibility() {
	aw, ok := f.window.(surface.AccessibilityWindow)
	if !ok {
		return
	}
	if f.tabMgr == nil {
		aw.SetAccessibility(nil)
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil {
		aw.SetAccessibility(nil)
		return
	}
	sess := tab.Session()
	if sess == nil {
		aw.SetAccessibility(nil)
		return
	}
	f.publishAccessibilityAt(aw, sess, f.sched.ViewportForLayer(tab.Layer()).Offset)
}

func (f *framePath) publishAccessibilityAt(aw surface.AccessibilityWindow, sess *engine.Session, offset frame.Point) {
	aw.SetAccessibility(f.shiftedAX(sess, offset))
}

func (f *framePath) shiftedAX(sess *engine.Session, offset frame.Point) []ax.Node {
	effectiveDPR := f.effectiveScale()
	nodes := sess.AccessibilityTree()
	return f.axShifter.Shift(nodes, sess.AccessibilityGeneration(),
		float32(offset.X)/effectiveDPR, float32(offset.Y)/effectiveDPR)
}

func (f *framePath) scheduleInspectRepaint(tab *tabs.Tab) {
	if tab == nil {
		return
	}
	f.inspectRepaintMu.Lock()
	if browser.ContainsTab(f.inspectRepaintPending, tab) {
		f.inspectRepaintMu.Unlock()
		return
	}
	f.inspectRepaintPending = append(f.inspectRepaintPending, tab)
	f.inspectRepaintMu.Unlock()
}

func (f *framePath) drainInspectRepaints() {
	f.inspectRepaintMu.Lock()
	pending := f.inspectRepaintPending
	f.inspectRepaintPending = nil
	f.inspectRepaintMu.Unlock()
	if f.tabMgr == nil {
		return
	}
	browser.DrainInspectRepaints(pending, func(tab *tabs.Tab) bool {
		return tab != nil && f.tabMgr.TabByID(tab.ID()) == tab && tab.Session() != nil
	}, func(tab *tabs.Tab) {
		f.repaintTab(tab, frame.Rect{})
	})
}

func (f *framePath) docPoint(contentX, contentY int32) (float32, float32) {
	var offset frame.Point
	if f.sched != nil {
		offset = f.sched.Viewport().Offset
	}
	return browser.DocumentPoint(contentX, contentY, float32(f.config.dpr), float32(f.zoom), offset)
}
