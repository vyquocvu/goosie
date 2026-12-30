package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/tabs"
	"github.com/vyquocvu/goosie/internal/toolbar"
)

func (f *framePath) focusClick(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	return browser.ExecuteFocusClick(tab.Session(), contentX, contentY, browser.FocusClickDeps{
		DocPoint:               f.docPoint,
		SetIME:                 f.setWindowIME,
		SetIMEFromFocused:      func() { f.setWindowIME(tab.Session().FocusedEditable()) },
		ReflowAfterControlEdit: func() { f.reflowAfterControlEdit(tab) },
		RepaintEmpty:           func() { f.repaintTab(tab, frame.Rect{}) },
		ServiceFilePicker:      func() bool { return f.serviceFilePicker(tab) },
		DrainNavigation:        func() bool { return f.drainSessionNavigation(tab) },
		ReflowAfterControlChange: func() {
			f.reflowAfterControlChange(tab)
		},
		FocusDamage: func(prev frame.Rect) frame.Rect { return f.focusDamage(tab, prev) },
		RepaintDamage: func(r frame.Rect) {
			f.repaintTab(tab, r)
		},
		ReportReflowError: func(err error) { fmt.Fprintln(os.Stderr, "goosie: reflow:", err) },
		ContentWidth:      func() float32 { return float32(f.contentWidth()) },
	})
}

func (f *framePath) focusDamage(tab *tabs.Tab, prev frame.Rect) frame.Rect {
	r := prev.Union(tab.Session().FocusDamageRect())
	if r.Empty() {
		return frame.Rect{}
	}
	const pad = 4
	scale := f.effectiveScale()
	return frame.RectF4(float32(r.X0-pad), float32(r.Y0-pad), float32(r.X1+pad), float32(r.Y1+pad)).ToDevice(scale)
}

func (f *framePath) afterAuxPress(tab *tabs.Tab) {
	sess := tab.Session()
	if sess == nil {
		return
	}
	browser.ExecuteAfterAuxPress(sess, browser.FocusClickDeps{
		SetIMEFromFocused: func() { f.setWindowIME(sess.FocusedEditable()) },
		RepaintEmpty:      func() { f.repaintTab(tab, frame.Rect{}) },
		ReportReflowError: func(err error) { fmt.Fprintln(os.Stderr, "goosie: reflow:", err) },
		ContentWidth:      func() float32 { return float32(f.contentWidth()) },
	})
}

func (f *framePath) rightPress(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	return browser.ExecuteRightPress(tab.Session(), dx, dy, browser.AuxPressDeps{
		DrainNavigation: func() { f.drainSessionNavigation(tab) },
		AfterAuxPress:   func() { f.afterAuxPress(tab) },
	})
}

func (f *framePath) rightRelease(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	return browser.ExecuteRightRelease(tab.Session(), dx, dy, browser.AuxPressDeps{
		DrainNavigation: func() { f.drainSessionNavigation(tab) },
		AfterAuxPress:   func() { f.afterAuxPress(tab) },
	})
}

func (f *framePath) middlePress(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	return browser.ExecuteMiddlePress(tab.Session(), dx, dy, browser.AuxPressDeps{
		DrainNavigation: func() { f.drainSessionNavigation(tab) },
		AfterAuxPress:   func() { f.afterAuxPress(tab) },
	})
}

func (f *framePath) middleRelease(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	info := f.hitTestLinkInfo(contentX, contentY)
	dx, dy := f.docPoint(contentX, contentY)
	return browser.ExecuteMiddleRelease(tab.Session(), dx, dy, info.href, browser.MiddleReleaseDeps{
		ResolveLink:     func(href string) string { return resolveHref(tab.URL(), href) },
		OpenBackground:  func(targetURL string) { f.openLinkInBackgroundTab(tab, targetURL) },
		DrainNavigation: func() { f.drainSessionNavigation(tab) },
	})
}

type contentDragGesture = browser.PointerDragGesture

func pointerActionKind(action surface.PointerAction) browser.PointerActionKind {
	switch action {
	case surface.PointerPress:
		return browser.PointerActionPress
	case surface.PointerMotion:
		return browser.PointerActionMotion
	case surface.PointerRelease:
		return browser.PointerActionRelease
	}
	return browser.PointerActionOther
}

func (f *framePath) pointerDrag(action surface.PointerAction, contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	var sess browser.DragSession
	var tabAny any
	if tab != nil && tab.Session() != nil {
		sess = tab.Session()
		tabAny = tab
	}
	return browser.PointerDrag(&f.contentDrag, pointerActionKind(action), contentX, contentY, sess, browser.PointerDragDeps{
		DocPoint: f.docPoint,
		Repaint: func(tabAny any) {
			if tab, ok := tabAny.(*tabs.Tab); ok {
				f.repaintDrag(tab)
			}
		},
		ActivateLink: func(x, y int32) bool {
			info := f.hitTestLinkInfo(x, y)
			if info.href == "" {
				return false
			}
			f.handleLinkActivation(info)
			return true
		},
		FocusClick: func(x, y int32) { f.focusClick(x, y) },
		Tab:        tabAny,
	})
}

func (f *framePath) cancelPointerDrag() bool {
	return browser.CancelPointerDrag(&f.contentDrag, func(tabAny any) {
		if tab, ok := tabAny.(*tabs.Tab); ok {
			f.repaintDrag(tab)
		}
	})
}

func (f *framePath) repaintDrag(tab *tabs.Tab) {
	if f.sched != nil && tab != nil {
		f.repaintTab(tab, frame.Rect{})
	}
}

func (f *framePath) hoverContent(contentX, contentY int32) {
	if f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	sess := tab.Session()
	dx, dy := f.docPoint(contentX, contentY)
	if !sess.SetHover(dx, dy) {
		return
	}
	if !sess.HasPseudoClassRule("hover") || sess.CanDeferControlEditReflow() {
		return
	}
	if sess.IsHoverGeometryNeutral() {
		if err := sess.RestyleForHover(); err != nil {
			fmt.Fprintln(os.Stderr, "goosie: restyle:", err)
		}
	} else {
		if err := sess.RestyleAndReflow(float32(f.contentWidth())); err != nil {
			fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
		}
	}
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) setContentActive(contentX, contentY int32, pressed bool) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	return tab.Session().SetActiveAt(dx, dy, pressed)
}

func (f *framePath) refreshActiveContent() {
	if f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil || !tab.Session().HasPseudoClassRule("active") {
		return
	}
	prevRect := tab.Session().FocusDamageRect()
	if err := tab.Session().RestyleAndReflow(float32(f.contentWidth())); err != nil {
		fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
	}
	newRect := tab.Session().FocusDamageRect()
	damageRect := prevRect.Union(newRect)
	f.repaintTab(tab, damageRect)
}

func (f *framePath) setWindowIME(on bool) {
	if f.window != nil {
		f.window.SetIME(on)
	}
}

func (f *framePath) syncContentFocus(tab *tabs.Tab) {
	if tab == nil || tab.Session() == nil || f.toolbar == nil {
		return
	}
	if browser.ShouldBlurAddressBar(tab.Session().Focused() != nil, f.toolbar.GetFocus() == toolbar.FocusAddress) {
		f.toolbar.Blur()
	}
	f.setWindowIME(tab.Session().FocusedEditable())
}

func (f *framePath) imeEvent(ev surface.Event) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	var action browser.IMEAction
	switch ev.IME {
	case surface.IMEMarked:
		action = browser.IMEActionMarked
	case surface.IMECommit:
		action = browser.IMEActionCommit
	default:
		return false
	}
	return browser.ExecuteIMEEvent(tab.Session(), action, ev.Text, browser.IMEEventDeps{
		Reflow:  func() { f.reflowAfterControlEdit(tab) },
		Repaint: func() { f.repaintTab(tab, frame.Rect{}) },
	})
}

func (f *framePath) dragSelect(action surface.PointerAction, contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	var sess browser.SelectionSession
	if tab != nil && tab.Session() != nil {
		sess = tab.Session()
	}
	return browser.DragSelect(pointerActionKind(action), contentX, contentY, sess, &f.selDrag, browser.DragSelectDeps{
		DocPoint: f.docPoint,
		Repaint: func(dirty frame.Rect) {
			f.repaintTab(tab, dirty)
		},
		SelectionDamage: func(r frame.Rect, ok bool) frame.Rect {
			return f.selectionDamage(tab, r, ok)
		},
		ReflowAfterControlEdit: func() { f.reflowAfterControlEdit(tab) },
	})
}

func (f *framePath) extendDocumentSelection(tab *tabs.Tab, key rune) bool {
	return browser.ExecuteExtendDocumentSelection(extendSelectionAdapter{sess: tab.Session()}, key, func(oldR frame.Rect, oldOK bool) frame.Rect {
		return f.selectionDamage(tab, oldR, oldOK)
	}, func(r frame.Rect) {
		f.repaintTab(tab, r)
	})
}

var selectDirectionByKind = []engine.SelectDirection{
	browser.SelectLeft:  engine.SelectLeft,
	browser.SelectRight: engine.SelectRight,
	browser.SelectUp:    engine.SelectUp,
	browser.SelectDown:  engine.SelectDown,
}

type extendSelectionAdapter struct{ sess *engine.Session }

func (a extendSelectionAdapter) SelectionBounds() (frame.Rect, bool) {
	return a.sess.SelectionBounds()
}

func (a extendSelectionAdapter) ExtendSelectionByKey(dir browser.SelectDirection) bool {
	return a.sess.ExtendSelectionByKey(selectDirectionByKind[dir])
}

func (f *framePath) copySelection() bool {
	tab := f.tabMgr.Active()
	var sess *engine.Session
	if tab != nil {
		sess = tab.Session()
	}
	return browser.ExecuteCopySelection(sess != nil, func() bool {
		return sess.HasSelection()
	}, func(text string) {
		if cb := platform.NewClipboard(); cb != nil {
			cb.Write(text)
		}
	}, func() string {
		return sess.SelectionText()
	})
}

func (f *framePath) reflowAfterControlEdit(tab *tabs.Tab) {
	if tab == nil || tab.Session() == nil {
		return
	}
	sess := tab.Session()
	if sess.CanDeferControlEditReflow() {
		return
	}
	var err error
	if sess.HasPseudoClassRule("placeholder-shown") || sess.HasValidityClassRules() {
		err = sess.RestyleAndReflow(float32(f.contentWidth()))
	} else if sess.FocusedInputValueDoesNotAffectLayout() || sess.FocusedTextareaValueDoesNotAffectLayout() {
		return
	} else {
		err = sess.Reflow(float32(f.contentWidth()))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
	}
}

func (f *framePath) pressModifierKey(key, code string, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	return browser.ExecutePressModifierKey(tab.Session(), key, code, mods&surface.ModShift != 0, mods&surface.ModControl != 0, mods&surface.ModOption != 0, mods&surface.ModCommand != 0)
}

func (f *framePath) releaseModifierKey(key, code string, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	return browser.ExecuteReleaseModifierKey(tab.Session(), key, code, mods&surface.ModShift != 0, mods&surface.ModControl != 0, mods&surface.ModOption != 0, mods&surface.ModCommand != 0)
}

func (f *framePath) contentKeyAction(ev surface.Event) bool {
	key, code := "", ""
	hasModifier := false
	if ev.Key == 0 {
		key, code, hasModifier = browser.ModifierKeyForUIEventsCode(surface.MacKeyCodeToUIEventsCode(ev.KeyCode))
	}
	return browser.ExecuteContentKeyAction(browser.RouteContentKey(ev.IMEHandled, ev.KeyAction == surface.KeyRelease, ev.Key == 0, hasModifier), browser.ContentKeyActionDeps{
		IMEHandled:      func() bool { return f.contentKeyIMEHandled(ev) },
		PressModifier:   func() bool { return f.pressModifierKey(key, code, ev.Mods) },
		ReleaseModifier: func() bool { return f.releaseModifierKey(key, code, ev.Mods) },
		ReleaseKey:      func() bool { return f.releaseContentKey(ev.Key, ev.Mods) },
		PressKey:        func() bool { return f.contentKey(ev.Key, ev.Mods) },
	})
}

func (f *framePath) contentKeyIMEHandled(ev surface.Event) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	tab.Session().DispatchComposingKeyDown(surface.MacKeyCodeToUIEventsCode(ev.KeyCode))
	return true
}

func (f *framePath) contentKey(key rune, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	var sess *engine.Session
	if tab != nil {
		sess = tab.Session()
	}
	shift := mods&surface.ModShift != 0
	ctrl := mods&surface.ModControl != 0
	alt := mods&surface.ModOption != 0
	meta := mods&surface.ModCommand != 0
	cmd := ctrl || meta
	keyName := browser.ContentKeyName(key)
	return browser.ExecuteContentKeySequence(browser.ContentKeySequenceDeps{
		HasTabSession: func() bool { return tab != nil && sess != nil },
		Activate: func() bool {
			return browser.DispatchContentKeyActivation(sess, key, keyName, shift, ctrl, alt, meta, browser.ContentKeyActivateDeps{
				IsActivatable:          engine.IsActivatable,
				IsSpaceActivatable:     engine.IsSpaceActivatable,
				RefreshActiveContent:   f.refreshActiveContent,
				ReflowAfterControlEdit: func() { f.reflowAfterControlEdit(tab) },
				Repaint:                func() { f.repaintTab(tab, frame.Rect{}) },
				ReportReflowError:      func(err error) { fmt.Fprintln(os.Stderr, "goosie: reflow:", err) },
				ContentWidth:           func() float32 { return float32(f.contentWidth()) },
			})
		},
		PreEdit: func() bool {
			return browser.DispatchContentKeyPreEdit(sess, keyName, key, shift, ctrl, alt, meta, browser.ContentKeyDispatchDeps{
				MediaKey:           func() bool { return f.mediaKey(tab, key) },
				ExtendSelection:    func() bool { return f.extendDocumentSelection(tab, key) },
				ScrollContentKey:   func() bool { return f.scrollContentKey(tab, key, shift) },
				ScrollContentArrow: func() bool { return f.scrollContentArrow(tab, key) },
				Repaint:            func() { f.repaintTab(tab, frame.Rect{}) },
			})
		},
		CmdShortcuts: func() (bool, bool) {
			return browser.DispatchCmdShortcuts(sess, key, cmd, browser.CmdShortcutDeps{
				Clipboard: func() any {
					if cb := platform.NewClipboard(); cb != nil {
						return cb
					}
					return nil
				},
				Repaint: func() { f.repaintTab(tab, frame.Rect{}) },
				Reflow:  func() { f.reflowAfterControlEdit(tab) },
			})
		},
		Edit: func() bool {
			return browser.DispatchContentKeyEdit(contentKeyEditAdapter{captured: tab.Session(), tab: tab}, key, keyName, shift, ctrl, alt, meta, browser.ContentKeyEditDeps{
				Reflow:          func() { f.reflowAfterControlEdit(tab) },
				Repaint:         func() { f.repaintTab(tab, frame.Rect{}) },
				DrainNavigation: func() bool { return f.drainSessionNavigation(tab) },
				SetIMEOff:       func() { f.setWindowIME(false) },
			})
		},
	})
}

var editActionByKind = []engine.EditAction{
	browser.EditKindLeft:      engine.EditLeft,
	browser.EditKindRight:     engine.EditRight,
	browser.EditKindUp:        engine.EditUp,
	browser.EditKindDown:      engine.EditDown,
	browser.EditKindHome:      engine.EditHome,
	browser.EditKindEnd:       engine.EditEnd,
	browser.EditKindPageUp:    engine.EditPageUp,
	browser.EditKindPageDown:  engine.EditPageDown,
	browser.EditKindBackspace: engine.EditBackspace,
	browser.EditKindDelete:    engine.EditDelete,
	browser.EditKindEnter:     engine.EditEnter,
	browser.EditKindEscape:    engine.EditEscape,
	browser.EditKindRune:      engine.EditRune,
}

type contentKeyEditAdapter struct {
	captured *engine.Session
	tab      *tabs.Tab
}

func (a contentKeyEditAdapter) FocusedSelect() *dom.Node {
	return a.captured.FocusedSelect()
}

func (a contentKeyEditAdapter) MoveSelect(kind browser.EditKind) bool {
	return a.captured.MoveSelect(editActionByKind[kind])
}

func (a contentKeyEditAdapter) KeyPressCancelled(key string, shift, ctrl, alt, meta bool) bool {
	return a.captured.KeyPressCancelled(key, shift, ctrl, alt, meta)
}

func (a contentKeyEditAdapter) EditWithShift(kind browser.EditKind, key rune, shift bool) bool {
	return a.tab.Session().EditWithShift(editActionByKind[kind], key, shift)
}

func (f *framePath) releaseContentKey(key rune, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	sess := tab.Session()
	keyName := browser.ContentKeyName(key)
	if !sess.HasKeyDown(keyName) {
		return false
	}
	shift := mods&surface.ModShift != 0
	ctrl := mods&surface.ModControl != 0
	alt := mods&surface.ModOption != 0
	meta := mods&surface.ModCommand != 0
	return browser.ExecuteContentKeyRelease(sess, keyName, key, shift, ctrl, alt, meta, browser.ContentKeyReleaseDeps{
		RefreshActiveContent: f.refreshActiveContent,
		FinishActivation: func(focused *dom.Node, enter bool) bool {
			return f.finishKeyActivation(tab, focused, enter)
		},
	})
}

func (f *framePath) finishKeyActivation(tab *tabs.Tab, focused *dom.Node, enter bool) bool {
	if tab.Session() == nil {
		return false
	}
	tag, href := "", ""
	if focused != nil {
		tag = focused.Data
		if enter && tag == "a" {
			href = focused.GetAttribute("href")
		}
	}
	return browser.ExecuteFinishKeyActivation(tag, href, enter, browser.FinishKeyActivationDeps{
		HandleLinkClick:          f.handleLinkClick,
		ServiceFilePicker:        func() bool { return f.serviceFilePicker(tab) },
		DrainNavigation:          func() bool { return f.drainSessionNavigation(tab) },
		ReflowAfterControlChange: func() { f.reflowAfterControlChange(tab) },
	})
}

func (f *framePath) scrollContentKey(tab *tabs.Tab, key rune, shift bool) bool {
	hasLayer := tab != nil && tab.Layer() != nil
	var vp frame.Viewport
	var layerBottomY1 int32
	if f.sched != nil && hasLayer {
		vp = f.sched.Viewport()
		layerBottomY1 = tab.Layer().Bounds.Y1
	}
	return browser.ExecuteScrollContentKey(f.sched != nil, tab != nil, hasLayer, key, shift, vp.Offset.Y, vp.Size.H, layerBottomY1, func(y int32) bool {
		return f.scrollContentTo(tab, vp, y)
	})
}

func (f *framePath) scrollContentArrow(tab *tabs.Tab, key rune) bool {
	hasLayer := tab != nil && tab.Layer() != nil
	var vp frame.Viewport
	if f.sched != nil && hasLayer {
		vp = f.sched.Viewport()
	}
	return browser.ExecuteScrollContentArrow(f.sched != nil, tab != nil, hasLayer, key, func() int32 {
		step := int32(math.Round(40 * f.scrollScale()))
		if step < 1 {
			step = 1
		}
		return step
	}, vp.Offset.X, vp.Offset.Y, func(x, y int32) bool {
		return f.scrollContentToXY(tab, vp, x, y)
	})
}

func (f *framePath) scrollContentTo(tab *tabs.Tab, vp frame.Viewport, y int32) bool {
	return f.scrollContentToXY(tab, vp, vp.Offset.X, y)
}

func (f *framePath) scrollContentToXY(tab *tabs.Tab, vp frame.Viewport, x, y int32) bool {
	var bounds frame.Rect
	hasLayer := tab != nil && tab.Layer() != nil
	if hasLayer {
		bounds = tab.Layer().Bounds
	}
	return browser.ExecuteScrollContentToXY(x, y, browser.ScrollXYDeps{
		HasTab:       tab != nil,
		HasLayer:     hasLayer,
		HasScheduler: f.sched != nil,
		BoundsMaxX:   bounds.X1,
		BoundsMaxY:   bounds.Y1,
		ViewportW:    vp.Size.W,
		ViewportH:    vp.Size.H,
		OffsetX:      vp.Offset.X,
		OffsetY:      vp.Offset.Y,
		Apply: func(nx, ny int32) {
			vp.Offset.X = nx
			vp.Offset.Y = ny
			f.sched.SetViewport(vp)
			tab.SetScrollX(nx)
			tab.SetScrollY(ny)
			if sess := tab.Session(); sess != nil {
				f.syncSessionScroll(sess, vp.Offset)
			}
			f.publishAccessibility()
		},
	})
}

func (f *framePath) handleContentScroll(ev surface.Event) bool {
	if f.tabMgr == nil || f.sched == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	return browser.ExecuteContentScroll(tab.Session(), ev.Pos.X, ev.Pos.Y, ev.Delta.X, ev.Delta.Y, ev.At, browser.ContentScrollDeps{
		DocPoint:    f.docPoint,
		ScrollScale: f.scrollScale,
		Repaint:     func() { f.repaintTab(tab, frame.Rect{}) },
		SubmitScroll: func(deltaX, deltaY int32, at time.Time) {
			_ = f.sched.SubmitScroll(frame.Point{X: deltaX, Y: deltaY}, at)
		},
	})
}

func (f *framePath) drainSessionNavigation(tab *tabs.Tab) bool {
	if tab == nil || tab.Session() == nil {
		return false
	}
	handled := false
	if sub, ok := tab.Session().PopSubmittedForm(); ok {
		f.handleFormSubmission(tab, sub)
		handled = true
		if f.tabMgr.Active() != tab {
			return true
		}
	}
	for {
		request, ok := tab.Session().PopNavigation()
		if !ok {
			break
		}
		f.handleScriptNavigation(tab, request)
		handled = true
	}
	return handled
}

func (f *framePath) handleFormSubmission(tab *tabs.Tab, sub *engine.FormSubmission) {
	if tab == nil || sub == nil {
		return
	}
	source := tab
	needsContext, name := browser.FormTargetContext(sub.Target)
	browser.ExecuteFormSubmission(browser.FormSubmissionDeps{
		ResolveTarget: func() string {
			targetURL := resolveHref(tab.URL(), sub.Action)
			if targetURL == "" {
				targetURL = tab.URL()
			}
			return targetURL
		},
		NeedsContext: needsContext,
		Name:         name,
		FindNamed: func() any {
			if existing := f.findNamedTab(name); existing != nil {
				return existing
			}
			return nil
		},
		SwitchTo: func(tabAny any) { f.switchTab(tabAny.(*tabs.Tab).ID()) },
		NewTab:   func() { f.newTab() },
		ActiveTab: func() any {
			if active := f.tabMgr.Active(); active != nil {
				return active
			}
			return nil
		},
		CurrentTab:    func() any { return tab },
		SetCurrentTab: func(tabAny any) { tab = tabAny.(*tabs.Tab) },
		SameTab:       func(a, b any) bool { return a == b },
		SetName:       func(tabAny any, name string) { tabAny.(*tabs.Tab).SetName(name) },
		MethodKind:    browser.FormMethodKindFor(sub.Method),
		Encoded:       func() string { return sub.Encoded },
		Enctype:       func() string { return sub.Enctype },
		NavigateGet: func(targetURL string) {
			f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(source, targetURL))
		},
		NavigatePost: func(targetURL, contentType string) {
			f.navigateTabRequestWithTrust(targetURL, history.TransitionLink, navRequest{
				Method:      "POST",
				ContentType: contentType,
				Body:        sub.Encoded,
			}, f.navigationTrustForTarget(source, targetURL))
		},
	})
}

func (f *framePath) handleContextMenu(contentX, contentY, winX, winY int32) {
	cw, ok := f.window.(*chromeWindow)
	if !ok || cw.contextMenu == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	docX, docY := f.docPoint(contentX, contentY)
	_, _, canBack := tab.History().PeekBack()
	_, _, canForward := tab.History().PeekForward()
	browser.ExecuteContextMenuShow(tab.Session(), tab.URL(), docX, docY, canBack, canForward, browser.ContextMenuShowDeps{
		BuildItems: func(linkURL, imageURL, selText, focusedText string, isEditable, canBack, canForward bool) []browser.ContextMenuItem {
			return BuildContextMenuItems(linkURL, imageURL, selText, focusedText, isEditable, canBack, canForward)
		},
		WindowSize: func() (int32, int32) {
			winW := int32(f.contentWidth()) * cw.sc()
			winH := int32(f.contentHeight()) * cw.sc()
			cw.extentMu.Lock()
			chrome, out := cw.chromeBitmap, cw.outBitmap
			cw.extentMu.Unlock()
			return browser.ContextMenuWindowSize(winW, winH, cw.sc(), bitmapWidth(chrome), chrome != nil, bitmapHeight(out), out != nil)
		},
		Show: func(items []browser.ContextMenuItem, winW, winH int32) {
			cw.contextMenu.Show(winX, winY, winW, winH, items, cw.sc())
		},
	})
}

func bitmapWidth(b *frame.Bitmap) int {
	if b == nil {
		return 0
	}
	return b.W
}

func bitmapHeight(b *frame.Bitmap) int {
	if b == nil {
		return 0
	}
	return b.H
}

func (f *framePath) handleContextMenuAction(action, data string) {
	browser.ExecuteContextMenuAction(action, data, browser.ContextMenuActionDeps{
		OpenNewTabFollowLink: func() {
			browser.ExecuteOpenNewTabFollowLink(data, func(d string) browser.NavigationTrust {
				if tab := f.tabMgr.Active(); tab != nil {
					return f.navigationTrustForTarget(tab, d)
				}
				return untrustedNavigation
			}, func() { f.newTab() }, func(u string, trust browser.NavigationTrust) {
				f.navigateTabTransitionWithTrust(u, history.TransitionTyped, trust)
			})
		},
		CopyData: func(d string) {
			if cb := platform.NewClipboard(); cb != nil {
				cb.Write(d)
			}
		},
		CopySelection: func() { f.copySelection() },
		Cut: func() {
			tab := f.tabMgr.Active()
			var sess *engine.Session
			if tab != nil {
				sess = tab.Session()
			}
			browser.ExecuteContextMenuCut(sess != nil, func() string {
				return sess.FocusedText()
			}, func(text string) {
				if cb := platform.NewClipboard(); cb != nil {
					cb.Write(text)
				}
			}, func() { sess.SelectAllControl() }, func(text string) { sess.InsertText(text) }, func() {
				f.repaintTab(tab, frame.Rect{})
			})
		},
		Paste: func() {
			tab := f.tabMgr.Active()
			var sess *engine.Session
			if tab != nil {
				sess = tab.Session()
			}
			browser.ExecuteContextMenuPaste(func() string {
				if cb := platform.NewClipboard(); cb != nil {
					return cb.Read()
				}
				return ""
			}, func() bool { return sess != nil }, func(text string) bool {
				return sess.InsertText(text)
			}, func() error {
				return sess.Reflow(float32(f.contentWidth()))
			}, func(err error) {
				fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
			}, func() {
				f.repaintTab(tab, frame.Rect{})
			})
		},
		SelectAll: func() {
			tab := f.tabMgr.Active()
			var sess *engine.Session
			if tab != nil {
				sess = tab.Session()
			}
			browser.ExecuteContextMenuSelectAll(sess != nil, func() bool {
				return sess.FocusedEditable()
			}, func() { sess.SelectAllControl() }, func() { sess.SelectAll() }, func() {
				f.repaintTab(tab, frame.Rect{})
			})
		},
		SearchGoogle: func(d string) { f.navigateTab(browser.GoogleSearchURL(d)) },
		Back:         func() { f.traverseTab(-1) },
		Forward:      func() { f.traverseTab(1) },
		Reload:       func() { f.reloadTab() },
		ViewSource:   func() { f.viewSourceCurrentTab() },
		NavigateInternal: func(u string) {
			f.navigateTab(u)
		},
		PrintPDF: func() { f.printActiveTabToPDF() },
		NewWindow: func() {
			if f.newWindow != nil {
				f.newWindow()
			}
		},
	})
}

func (f *framePath) viewSourceCurrentTab() {
	browser.ExecuteViewSourceTab(f.tabMgr != nil, func() string {
		if active := f.tabMgr.Active(); active != nil {
			return active.URL()
		}
		return ""
	}, func() { f.newTab() }, func(u string) { f.navigateTab(u) })
}

func (f *framePath) printActiveTabToPDF() {
	tab := f.tabMgr.Active()
	outPath := filepath.Join(f.downloadDirectory(), "print.pdf")
	browser.ExecutePrintToPDF(tab != nil && tab.Session() != nil, outPath, func() error {
		return ExportSessionToPDF(tab.Session(), f.fonts, float32(f.config.dpr), outPath)
	}, func(err error) {
		fmt.Fprintf(os.Stderr, "goosie: print to PDF error: %v\n", err)
	}, func(path string) {
		fmt.Printf("goosie: document printed to PDF at %s\n", path)
	})
}

const (
	minZoom  = browser.MinZoom
	maxZoom  = browser.MaxZoom
	zoomStep = browser.ZoomStep
)

func (f *framePath) ZoomReset() {
	f.handleZoom(0)
}

func (f *framePath) ZoomPercent() string {
	return toolbar.FormatZoomPercent(f.zoom)
}

func (f *framePath) handleZoom(delta float64) {
	f.zoom = browser.NextZoom(f.zoom, delta)
	if f.toolbar != nil {
		f.toolbar.SetZoom(f.zoom)
	}
	f.handleResize(f.contentWidth(), f.contentHeight())
}

type linkActivation struct {
	href   string
	target string
	rel    string
}

func (f *framePath) hitTestLinkInfo(contentX, contentY int32) linkActivation {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return linkActivation{}
	}
	docX, docY := f.docPoint(contentX, contentY)
	info := tab.Session().HitTestLinkInfo(docX, docY)
	return linkActivation{href: info.Href, target: info.Target, rel: info.Rel}
}

func (f *framePath) handleLinkActivation(activation linkActivation) {
	hrefEmpty := activation.href == ""
	var tab *tabs.Tab
	targetURL := ""
	if !hrefEmpty {
		tab = f.tabMgr.Active()
		if tab != nil {
			targetURL = resolveHref(tab.URL(), activation.href)
		}
	}
	disposition, name := browser.ClassifyLinkTarget(activation.target, activation.rel)
	browser.ExecuteLinkActivation(hrefEmpty, tab != nil, targetURL, disposition, browser.LinkActivationDeps{
		OpenNewTab: func() { f.openLinkInNewTab(tab, targetURL, name) },
		NavigateSameTab: func() {
			f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(tab, targetURL))
		},
	})
}

func (f *framePath) findNamedTab(name string) *tabs.Tab {
	if name == "" || f.tabMgr == nil {
		return nil
	}
	tabs := f.tabMgr.Tabs()
	names := make([]string, len(tabs))
	for i, tab := range tabs {
		names[i] = tab.Name()
	}
	if idx := browser.FindNamedTabIndex(names, name); idx >= 0 {
		return tabs[idx]
	}
	return nil
}

func (f *framePath) openLinkInNewTab(source *tabs.Tab, targetURL, name string) {
	if f.tabMgr == nil {
		return
	}
	existing := f.findNamedTab(name)
	browser.ExecuteOpenLinkInNewTab(existing != nil, browser.OpenNewTabDeps{
		SwitchExisting: func() {
			f.switchTab(existing.ID())
			f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(existing, targetURL))
		},
		CreateAndNavigate: func() {
			f.newTab()
			active := f.tabMgr.Active()
			if active == nil || active == source {
				return
			}
			active.SetName(name)
			f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(source, targetURL))
		},
	})
}

func (f *framePath) openLinkInBackgroundTab(source *tabs.Tab, targetURL string) {
	if f.tabMgr == nil {
		return
	}
	browser.ExecuteOpenLinkInBackground(source.Incognito(), func(incognito bool) any {
		if incognito {
			return f.tabMgr.NewIncognitoTab()
		}
		return f.tabMgr.NewTab()
	}, func(tabAny any) {
		tab := tabAny.(*tabs.Tab)
		_, layer := blankLayer(f.devSize())
		tab.SetLayer(layer)
		tab.SetBGColor(frame.RGB(255, 255, 255))
	}, func(tabAny any) {
		f.navigateSpecificTabRequestWithTrustAndHistoryMode(tabAny.(*tabs.Tab), targetURL, history.TransitionLink, navRequest{}, f.navigationTrustForTarget(source, targetURL), false, false)
	})
}

func (f *framePath) handleLinkClick(href string) {
	f.handleLinkActivation(linkActivation{href: href})
}

func (f *framePath) hitTestLink(contentX, contentY int32) string {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return ""
	}
	docX, docY := f.docPoint(contentX, contentY)
	return tab.Session().HitTestLink(docX, docY)
}

func (f *framePath) hoverCursor(contentX, contentY int32) surface.Cursor {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return surface.CursorDefault
	}
	dx, dy := f.docPoint(contentX, contentY)
	if tab.Session().HitTestLink(dx, dy) != "" {
		return surface.CursorPointer
	}
	if tab.Session().HasControlAt(dx, dy) || tab.Session().HasTextAt(dx, dy) {
		return surface.CursorText
	}
	return surface.CursorDefault
}

func (f *framePath) runFind(query string) {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	tab := f.tabMgr.Active()
	var sess *engine.Session
	if tab != nil {
		sess = tab.Session()
	}
	browser.ExecuteRunFind(query, browser.RunFindDeps{
		HasToolbar: f.toolbar != nil,
		ResetState: func(q string) {
			f.findQuery = q
			f.findMatches = nil
			f.findIdx = 0
			f.toolbar.ResetFindCounts()
		},
		HasSession:     func() bool { return tab != nil && sess != nil },
		StoreSignature: func() { f.findSignature = findSignatureOf(sess) },
		IsBlankQuery:   func() bool { return strings.TrimSpace(query) == "" },
		ClearFind:      func() { sess.ClearFind() },
		Find: func() int {
			f.findMatches = sess.Find(query)
			return len(f.findMatches)
		},
		SetFindResult: func(count, idx int) { f.toolbar.SetFindResult(count, idx) },
		SetFindActive: func(idx int) { sess.SetFindActive(idx) },
		ScrollToMatch: func(idx int) { f.scrollToMatchLocked(idx) },
		Repaint:       func() { f.repaintTab(tab, frame.Rect{}) },
	})
}

type findSignature = browser.FindSignature

func findSignatureOf(sess *engine.Session) findSignature {
	wc := sess.WorkCounts()
	return browser.FindSignature{StyleResolves: wc.StyleResolves, LayoutBuilds: wc.LayoutBuilds}
}

func (f *framePath) refreshFind() {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	tab := f.tabMgr.Active()
	var sess *engine.Session
	if tab != nil {
		sess = tab.Session()
	}
	browser.ExecuteRefreshFind(browser.RefreshFindDeps{
		HasToolbar: f.toolbar != nil,
		QueryBlank: func() bool { return strings.TrimSpace(f.findQuery) == "" },
		ToolbarFindCounts: func() (bool, int) {
			active, _, idx := f.toolbar.FindCounts()
			return active, idx
		},
		HasSession: func() bool { return tab != nil && sess != nil },
		SignatureChanged: func() bool {
			sig := findSignatureOf(sess)
			if sig == f.findSignature {
				return false
			}
			f.findSignature = sig
			return true
		},
		FindMatches: func() int {
			f.findMatches = sess.Find(f.findQuery)
			return len(f.findMatches)
		},
		ZeroIdx:       func() { f.findIdx = 0 },
		SetIdx:        func(idx int) { f.findIdx = idx },
		SetFindResult: func(count, idx int) { f.toolbar.SetFindResult(count, idx) },
		SetFindActive: func(idx int) { sess.SetFindActive(idx) },
		Repaint:       func() { f.repaintTab(tab, frame.Rect{}) },
	})
}

func (f *framePath) findStep(backward bool) {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	browser.ExecuteFindStep(backward, browser.FindStepDeps{
		MatchCount: func() int { return len(f.findMatches) },
		StepIdx: func() int {
			f.findIdx = browser.StepFindIndex(f.findIdx, len(f.findMatches), backward)
			return f.findIdx
		},
		SetFindResult: func(count, idx int) { f.toolbar.SetFindResult(count, idx) },
		ScrollToMatch: func(idx int) { f.scrollToMatchLocked(idx) },
		SetFindActiveAndRepaint: func() {
			if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
				tab.Session().SetFindActive(f.findIdx)
				f.repaintTab(tab, frame.Rect{})
			}
		},
	})
}

func (f *framePath) scrollToMatchLocked(idx int) {
	tab := f.tabMgr.Active()
	valid := idx >= 0 && idx < len(f.findMatches) && tab != nil
	var y int32
	var vp frame.Viewport
	var size frame.Size
	if valid {
		m := f.findMatches[idx]
		effectiveDPR := float32(f.config.dpr) * float32(f.zoom)
		size = f.devSize()
		var layerBottomY1 int32
		hasLayer := false
		if layer := tab.Layer(); layer != nil {
			hasLayer = true
			layerBottomY1 = layer.Bounds.Y1
		}
		y = browser.MatchScrollY(m.Y0, effectiveDPR, hasLayer, layerBottomY1, size.H)
	}
	if f.sched != nil {
		vp = f.sched.Viewport()
	}
	browser.ExecuteScrollToMatch(valid, tab != nil, f.sched != nil, y, vp.Offset.Y, vp.Size, size, func() {
		vp.Offset.Y = y
		vp.Size = size
		f.sched.SetViewport(vp)
		tab.SetScrollY(y)
		if sess := tab.Session(); sess != nil {
			f.syncSessionScroll(sess, frame.Point{X: vp.Offset.X, Y: y})
		}
		f.publishAccessibility()
	})
}

func (f *framePath) closeFind() {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	browser.ExecuteCloseFind(browser.CloseFindDeps{
		ResetState: func() {
			f.findMatches = nil
			f.findIdx = 0
			f.findQuery = ""
			f.findSignature = findSignature{}
		},
		ClearFindIfSession: func() {
			if f.tabMgr != nil {
				if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
					tab.Session().ClearFind()
				}
			}
		},
		HasToolbar:      f.toolbar != nil,
		ResetFindCounts: func() { f.toolbar.ResetFindCounts() },
		FindActive: func() bool {
			active, _, _ := f.toolbar.FindCounts()
			return active
		},
		CloseFindBar: func() { f.toolbar.CloseFind() },
	})
}

func (f *framePath) clearFindHighlights() {
	if f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) switchTab(id uint64) {
	browser.ExecuteSwitchTab(id, browser.TabSwitchDeps{
		CloseFind: f.closeFind,
		SetIMEOff: func() { f.setWindowIME(false) },
		LockScroll: func() func() {
			f.scrollMu.Lock()
			return f.scrollMu.Unlock
		},
		ActiveTab: func() any {
			if tab := f.tabMgr.Active(); tab != nil {
				return tab
			}
			return nil
		},
		SaveScroll: func(tabAny any) {
			if f.sched != nil {
				tabAny.(*tabs.Tab).SetScrollY(f.sched.ScrollOffset().Y)
			}
		},
		SwitchTo: func(id uint64) { f.tabMgr.SwitchTo(id) },
		RestoreViewport: func(tabAny any) {
			if f.sched == nil {
				return
			}
			newTab := tabAny.(*tabs.Tab)
			if newTab.Layer() != nil {
				f.sched.SetPlan(frame.FramePlan{
					Serial:     newTab.Nav.Serial,
					Layers:     []*frame.Layer{newTab.Layer()},
					Background: newTab.BGColor(),
				})
			}
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{Y: newTab.ScrollY()},
				Size:   f.devSize(),
			})
		},
		PauseMedia:    func(tabAny any) { f.pauseMedia(tabAny.(*tabs.Tab)) },
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
		Publish:       func() { f.publishAccessibility() },
	})
}

func (f *framePath) newTab() {
	if f.tabMgr == nil {
		return
	}
	browser.ExecuteNewTab(browser.NewTabDeps{
		CloseFind: f.closeFind,
		ActiveTab: func() any {
			if tab := f.tabMgr.Active(); tab != nil {
				return tab
			}
			return nil
		},
		SaveScroll: func(tabAny any) {
			tabAny.(*tabs.Tab).SetScrollY(f.sched.ScrollOffset().Y)
		},
		CreateTab: func() (any, uint64) {
			tab := f.tabMgr.NewTab()
			return tab, tab.ID()
		},
		SwitchTo:      func(id uint64) { f.tabMgr.SwitchTo(id) },
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
		BlankLayer: func() any {
			_, layer := blankLayer(f.devSize())
			return layer
		},
		SetLayer: func(tabAny any, layerAny any) {
			tabAny.(*tabs.Tab).SetLayer(layerAny.(*frame.Layer))
		},
		SetBGColor: func(tabAny any) {
			tabAny.(*tabs.Tab).SetBGColor(frame.RGB(255, 255, 255))
		},
		PublishPlan: func(tabAny any, layerAny any) {
			tab := tabAny.(*tabs.Tab)
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{layerAny.(*frame.Layer)},
				Background: tab.BGColor(),
			})
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{Y: 0},
				Size:   f.devSize(),
			})
		},
		Publish: func() { f.publishAccessibility() },
	})
}

func (f *framePath) ensureActiveTabVisible() {
	if f.tabMgr == nil {
		return
	}
	n := int32(f.tabMgr.Count())
	w := int32(f.contentWidth())
	idx := f.tabMgr.ActiveIndex()
	f.tabMgr.SetTabScroll(tabs.EnsureTabVisible(idx, n, w, f.tabMgr.TabScroll()), n, w)
}

func releaseTabState(tab *tabs.Tab) {
	if tab == nil {
		return
	}
	tab.Nav.Mu.Lock()
	if tab.Nav.Cancel != nil {
		tab.Nav.Cancel()
		tab.Nav.Cancel = nil
	}
	tab.Nav.Mu.Unlock()
	if sess := tab.Session(); sess != nil {
		sess.Close()
	}
}

func (f *framePath) closeTab(id uint64) {
	if f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.TabByID(id)
	browser.ExecuteCloseTab(tab != nil, browser.CloseTabDeps{
		CloseFind: f.closeFind,
		ReleaseTab: func() {
			f.clearTrustedNavigationPrompt(id)
			f.dropResubmit(tab.ID())
			releaseTabState(tab)
		},
		CloseTabMgr:         func() { f.tabMgr.CloseTab(id) },
		HasWindowContexts:   f.windowContexts != nil,
		RemoveWindowContext: func() { f.windowContexts.removeTab(id) },
		ShowActive:          func() { f.showActiveTabAfterBatch() },
	})
}

func (f *framePath) closeOtherTabs(keepID uint64) {
	if f.tabMgr == nil {
		return
	}
	tabList := f.tabMgr.Tabs()
	ids := make([]uint64, len(tabList))
	pinned := make([]bool, len(tabList))
	for i, tab := range tabList {
		ids[i] = tab.ID()
		pinned[i] = tab.Pinned()
	}
	browser.ExecuteCloseOtherTabs(ids, pinned, keepID, browser.CloseTabsDeps{
		CloseFind: f.closeFind,
		ReleaseTab: func(idx int) {
			tab := tabList[idx]
			f.clearTrustedNavigationPrompt(tab.ID())
			f.dropResubmit(tab.ID())
			releaseTabState(tab)
		},
		CloseTabsMgr:        func() { f.tabMgr.CloseOtherTabs(keepID) },
		HasWindowContexts:   f.windowContexts != nil,
		RemoveWindowContext: func(id uint64) { f.windowContexts.removeTab(id) },
		ShowActive:          func() { f.showActiveTabAfterBatch() },
	})
}

func (f *framePath) closeTabsToRight(fromID uint64) {
	if f.tabMgr == nil {
		return
	}
	tabList := f.tabMgr.Tabs()
	ids := make([]uint64, len(tabList))
	pinned := make([]bool, len(tabList))
	for i, tab := range tabList {
		ids[i] = tab.ID()
		pinned[i] = tab.Pinned()
	}
	browser.ExecuteCloseTabsToRight(ids, pinned, browser.FindTabIndex(ids, fromID), browser.CloseTabsDeps{
		CloseFind: f.closeFind,
		ReleaseTab: func(idx int) {
			tab := tabList[idx]
			f.clearTrustedNavigationPrompt(tab.ID())
			f.dropResubmit(tab.ID())
			releaseTabState(tab)
		},
		CloseTabsMgr:        func() { f.tabMgr.CloseTabsToRight(fromID) },
		HasWindowContexts:   f.windowContexts != nil,
		RemoveWindowContext: func(id uint64) { f.windowContexts.removeTab(id) },
		ShowActive:          func() { f.showActiveTabAfterBatch() },
	})
}

func (f *framePath) toggleTabPin(id uint64) {
	browser.ExecuteToggleTabPin(f.tabMgr != nil, browser.ToggleTabPinDeps{
		TogglePin:     func() { f.tabMgr.TogglePin(id) },
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
	})
}

func (f *framePath) showActiveTabAfterBatch() {
	var tab *tabs.Tab
	tabCount := 0
	if f.tabMgr != nil {
		tab = f.tabMgr.Active()
		tabCount = f.tabMgr.Count()
	}
	browser.ExecuteShowActiveTabAfterBatch(f.tabMgr != nil, tabCount, tab != nil, tab != nil && tab.Layer() != nil, browser.ShowActiveTabDeps{
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
		PublishPlan: func() {
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{tab.Layer()},
				Background: tab.BGColor(),
			})
		},
		SetViewport: func() {
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{Y: tab.ScrollY()},
				Size:   f.devSize(),
			})
		},
		Publish: func() { f.publishAccessibility() },
	})
}

func (f *framePath) handleTabContextMenuAction(action, data string) {
	cls := browser.ClassifyTabContextMenuAction(action)
	id, err := strconv.ParseUint(data, 10, 64)
	browser.ExecuteTabContextMenuAction(cls, err == nil && f.tabMgr != nil, browser.TabContextMenuExecDeps{
		NewTab:    func() { f.newTab() },
		ReopenTab: func() { f.reopenTab() },
		SwitchAndReload: func() {
			if f.tabMgr.TabByID(id) != nil {
				f.switchTab(id)
				f.reloadTab()
			}
		},
		SwitchAndDuplicate: func() {
			if f.tabMgr.TabByID(id) != nil {
				f.switchTab(id)
				f.duplicateTab()
			}
		},
		TogglePin:   func() { f.toggleTabPin(id) },
		Close:       func() { f.closeTab(id) },
		CloseOthers: func() { f.closeOtherTabs(id) },
		CloseRight:  func() { f.closeTabsToRight(id) },
	})
}

func (f *framePath) reopenTab() {
	if f.tabMgr == nil {
		return
	}
	var layerUsed *frame.Layer
	browser.ExecuteReopenTab(browser.ReopenTabDeps{
		CloseFind: f.closeFind,
		ActiveTab: func() any {
			if tab := f.tabMgr.Active(); tab != nil {
				return tab
			}
			return nil
		},
		SaveScroll: func(tabAny any) {
			tabAny.(*tabs.Tab).SetScrollY(f.sched.ScrollOffset().Y)
		},
		Reopen: func() (any, bool) {
			tab, ok := f.tabMgr.ReopenTab()
			if !ok || tab == nil {
				return nil, false
			}
			return tab, true
		},
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
		SetupBlank: func(tabAny any) {
			tab := tabAny.(*tabs.Tab)
			_, layer := blankLayer(f.devSize())
			layerUsed = layer
			tab.SetLayer(layer)
			tab.SetBGColor(frame.RGB(255, 255, 255))
		},
		PublishPlanViewport: func(tabAny any) {
			tab := tabAny.(*tabs.Tab)
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{layerUsed},
				Background: tab.BGColor(),
			})
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{Y: tab.ScrollY()},
				Size:   f.devSize(),
			})
		},
		Publish:           func() { f.publishAccessibility() },
		TabURL:            func(tabAny any) string { return tabAny.(*tabs.Tab).URL() },
		NavigateNoHistory: func(u string) { f.navigateTabNoHistory(u) },
	})
}

func (f *framePath) duplicateTab() {
	if f.tabMgr == nil {
		return
	}
	var layerUsed *frame.Layer
	browser.ExecuteDuplicateTab(browser.DuplicateTabDeps{
		CloseFind: f.closeFind,
		ActiveTab: func() any {
			if tab := f.tabMgr.Active(); tab != nil {
				return tab
			}
			return nil
		},
		SaveScroll: func(tabAny any) {
			tabAny.(*tabs.Tab).SetScrollY(f.sched.ScrollOffset().Y)
		},
		Duplicate: func(activeAny any) (any, bool) {
			tab, ok := f.tabMgr.DuplicateTab(activeAny.(*tabs.Tab).ID())
			if !ok || tab == nil {
				return nil, false
			}
			return tab, true
		},
		EnsureVisible: func() { f.ensureActiveTabVisible() },
		SyncToolbar:   func() { f.syncTabToToolbar() },
		SetupBlank: func(tabAny any) {
			tab := tabAny.(*tabs.Tab)
			_, layer := blankLayer(f.devSize())
			layerUsed = layer
			tab.SetLayer(layer)
			tab.SetBGColor(frame.RGB(255, 255, 255))
		},
		PublishPlanViewport: func(tabAny any) {
			tab := tabAny.(*tabs.Tab)
			f.sched.SetPlan(frame.FramePlan{
				Serial:     tab.Nav.Serial,
				Layers:     []*frame.Layer{layerUsed},
				Background: tab.BGColor(),
			})
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{Y: tab.ScrollY()},
				Size:   f.devSize(),
			})
		},
		Publish:           func() { f.publishAccessibility() },
		TabURL:            func(tabAny any) string { return tabAny.(*tabs.Tab).URL() },
		NavigateNoHistory: func(u string) { f.navigateTabNoHistory(u) },
	})
}

func (f *framePath) toggleReaderMode() {
	if f.tabMgr == nil {
		return
	}
	active := f.tabMgr.Active()
	if active == nil {
		return
	}
	action, target := browser.ReaderToggleDecision(active.URL())
	switch action {
	case browser.ReaderToggleExitToURL:
		f.navigateTab(target)
	case browser.ReaderToggleEnter:
		f.navigateTab(target)
	}
}
