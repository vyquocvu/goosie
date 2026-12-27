package main

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/tabs"
	"github.com/vyquocvu/goosie/internal/toolbar"
	"github.com/vyquocvu/goosie/internal/viewsource"
)

func (f *framePath) focusClick(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	if tab.Session().BeginRangePointerDragAt(dx, dy) {
		f.setWindowIME(false)
		f.reflowAfterControlEdit(tab)
		f.repaintTab(tab, frame.Rect{})
		return true
	}

	prevFocusRect := tab.Session().FocusDamageRect()
	tab.Session().SetUserActivation(true)
	activated := tab.Session().ClickAt(dx, dy)
	tab.Session().SetUserActivation(false)
	if activated {
		if tab.Session().PressFocusChanged() {
			f.setWindowIME(tab.Session().FocusedEditable())
			if !tab.Session().CanDeferControlEditReflow() && (tab.Session().HasPseudoClassRule("focus") || tab.Session().HasPseudoClassRule("focus-within") || tab.Session().HasPseudoClassRule("focus-visible")) {
				if err := tab.Session().RestyleAndReflow(float32(f.contentWidth())); err != nil {
					fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
				}
			}
		}
		if f.serviceFilePicker(tab) {
			return true
		}
		if f.drainSessionNavigation(tab) {
			return true
		}
		f.reflowAfterControlChange(tab)
		return true
	}

	sess := tab.Session()
	if !sess.PressFocusChanged() {
		return false
	}
	f.setWindowIME(sess.FocusedEditable())
	didReflow := false
	if !sess.CanDeferControlEditReflow() && (sess.HasPseudoClassRule("focus") || sess.HasPseudoClassRule("focus-within") || sess.HasPseudoClassRule("focus-visible") || sess.HasPseudoClassRule("active")) {
		didReflow = true
		if err := sess.RestyleAndReflow(float32(f.contentWidth())); err != nil {
			fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
		}
	}
	if didReflow {
		f.repaintTab(tab, frame.Rect{})
	} else {
		f.repaintTab(tab, f.focusDamage(tab, prevFocusRect))
	}
	return true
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
	if sess == nil || !sess.PressFocusChanged() {
		return
	}
	f.setWindowIME(sess.FocusedEditable())
	if !sess.CanDeferControlEditReflow() && (sess.HasPseudoClassRule("focus") || sess.HasPseudoClassRule("focus-within") || sess.HasPseudoClassRule("focus-visible")) {
		if err := sess.RestyleAndReflow(float32(f.contentWidth())); err != nil {
			fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
		}
	}
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) rightPress(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	tab.Session().SetUserActivation(true)
	prevented := tab.Session().RightPressAt(dx, dy)
	tab.Session().SetUserActivation(false)
	f.drainSessionNavigation(tab)
	f.afterAuxPress(tab)
	return prevented
}

func (f *framePath) rightRelease(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	tab.Session().SetUserActivation(true)
	tab.Session().RightReleaseAt(dx, dy)
	tab.Session().SetUserActivation(false)
	f.drainSessionNavigation(tab)
	return true
}

func (f *framePath) middlePress(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	dx, dy := f.docPoint(contentX, contentY)
	tab.Session().SetUserActivation(true)
	tab.Session().MiddlePressAt(dx, dy)
	tab.Session().SetUserActivation(false)
	f.drainSessionNavigation(tab)
	f.afterAuxPress(tab)
	return true
}

func (f *framePath) middleRelease(contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	info := f.hitTestLinkInfo(contentX, contentY)
	dx, dy := f.docPoint(contentX, contentY)
	tab.Session().SetUserActivation(true)
	prevented, completed := tab.Session().MiddleReleaseAt(dx, dy)
	tab.Session().SetUserActivation(false)
	if completed && !prevented && info.href != "" {
		if targetURL := resolveHref(tab.URL(), info.href); targetURL != "" {
			f.openLinkInBackgroundTab(tab, targetURL)
		}
	}
	f.drainSessionNavigation(tab)
	return true
}

type contentDragGesture struct {
	source       *dom.Node
	tab          *tabs.Tab
	session      *engine.Session
	startX       int32
	startY       int32
	started      bool
	startAttempt bool
}

func (f *framePath) pointerDrag(action surface.PointerAction, contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		f.contentDrag = nil
		return false
	}
	sess := tab.Session()
	if g := f.contentDrag; g != nil && action != surface.PointerPress {
		tab, sess = g.tab, g.session
		if tab == nil || sess == nil {
			f.contentDrag = nil
			return false
		}
	}
	switch action {
	case surface.PointerPress:
		f.contentDrag = nil
		dx, dy := f.docPoint(contentX, contentY)
		source := sess.DraggableElementAt(dx, dy)
		if source == nil {
			return false
		}
		f.contentDrag = &contentDragGesture{source: source, tab: tab, session: sess, startX: contentX, startY: contentY}
		return true
	case surface.PointerMotion:
		g := f.contentDrag
		if g == nil {
			return false
		}
		dx := float64(contentX - g.startX)
		dy := float64(contentY - g.startY)
		if !g.started && dx*dx+dy*dy < 25 {
			return true
		}
		if !g.started && !g.startAttempt {
			g.startAttempt = true
			startX, startY := f.docPoint(g.startX, g.startY)
			if sess.DraggableElementAt(startX, startY) == g.source {
				sess.SetUserActivation(true)
				g.started = sess.StartDrag(startX, startY)
				sess.SetUserActivation(false)
			}
			if g.started {
				f.repaintDrag(tab)
			}
		}
		if g.started {
			docX, docY := f.docPoint(contentX, contentY)
			sess.DragTo(docX, docY)
			f.repaintDrag(tab)
		}
		return true
	case surface.PointerRelease:
		g := f.contentDrag
		if g == nil {
			return false
		}
		f.contentDrag = nil
		if g.started {
			docX, docY := f.docPoint(contentX, contentY)
			sess.EndDrag(docX, docY)
			f.repaintDrag(tab)
			return true
		}
		releaseX, releaseY := f.docPoint(contentX, contentY)
		if sess.DraggableElementAt(releaseX, releaseY) == g.source {
			if info := f.hitTestLinkInfo(g.startX, g.startY); info.href != "" {
				f.handleLinkActivation(info)
			} else {
				f.focusClick(g.startX, g.startY)
			}
		}
		return true
	}
	return false
}

func (f *framePath) cancelPointerDrag() bool {
	g := f.contentDrag
	if g == nil {
		return false
	}
	f.contentDrag = nil
	if !g.started {
		return true
	}
	if g.session == nil || g.tab == nil {
		return true
	}
	g.session.CancelDrag()
	f.repaintDrag(g.tab)
	return true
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
	if tab.Session().Focused() != nil && f.toolbar.GetFocus() == toolbar.FocusAddress {
		f.toolbar.Blur()
	}
	f.setWindowIME(tab.Session().FocusedEditable())
}

func (f *framePath) imeEvent(ev surface.Event) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	switch ev.IME {
	case surface.IMEMarked:
		if tab.Session().SetMarked(ev.Text) {
			f.reflowAfterControlEdit(tab)
			f.repaintTab(tab, frame.Rect{})
		}
		return true
	case surface.IMECommit:
		if tab.Session().CommitText(ev.Text) {
			f.reflowAfterControlEdit(tab)
		}
		f.repaintTab(tab, frame.Rect{})
		return true
	}
	return false
}

func (f *framePath) dragSelect(action surface.PointerAction, contentX, contentY int32) bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	switch action {
	case surface.PointerPress:
		if tab.Session().Focused() != nil {
			return false
		}
		dx, dy := f.docPoint(contentX, contentY)
		oldR, oldOK := tab.Session().SelectionBounds()
		changed := tab.Session().SelectAt(dx, dy)
		f.selDrag = true
		if changed {
			f.repaintTab(tab, f.selectionDamage(tab, oldR, oldOK))
		}
		return true
	case surface.PointerMotion:
		dx, dy := f.docPoint(contentX, contentY)
		if tab.Session().MoveRangePointerDragAt(dx, dy) {
			f.reflowAfterControlEdit(tab)
			if newR, ok := tab.Session().SelectionBounds(); ok {
				f.repaintTab(tab, f.selectionDamage(tab, newR, true))
			} else {
				f.repaintTab(tab, frame.Rect{})
			}
			return true
		}
		if !f.selDrag {
			return false
		}
		oldR, oldOK := tab.Session().SelectionBounds()
		if !tab.Session().SelectTo(dx, dy) {
			return true
		}
		f.repaintTab(tab, f.selectionDamage(tab, oldR, oldOK))
		return true
	case surface.PointerRelease:
		dx, dy := f.docPoint(contentX, contentY)
		if tab.Session().EndRangePointerDragAt(dx, dy) {
			if newR, ok := tab.Session().SelectionBounds(); ok {
				f.repaintTab(tab, f.selectionDamage(tab, newR, true))
			} else {
				f.repaintTab(tab, frame.Rect{})
			}
			return true
		}
		wasDragging := f.selDrag
		f.selDrag = false
		return wasDragging
	}
	return false
}

func (f *framePath) extendDocumentSelection(tab *tabs.Tab, key rune) bool {
	var dir engine.SelectDirection
	switch key {
	case 0xF702:
		dir = engine.SelectLeft
	case 0xF703:
		dir = engine.SelectRight
	case 0xF700:
		dir = engine.SelectUp
	case 0xF701:
		dir = engine.SelectDown
	default:
		return false
	}
	sess := tab.Session()
	oldR, oldOK := sess.SelectionBounds()
	if !sess.ExtendSelectionByKey(dir) {
		return false
	}
	f.repaintTab(tab, f.selectionDamage(tab, oldR, oldOK))
	return true
}

func (f *framePath) copySelection() bool {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil || !tab.Session().HasSelection() {
		return false
	}
	if cb := platform.NewClipboard(); cb != nil {
		cb.Write(tab.Session().SelectionText())
	}
	return true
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

func contentKeyName(key rune) string {
	switch key {
	case '\t':
		return "Tab"
	case '\r', '\n':
		return "Enter"
	case 0xF700:
		return "ArrowUp"
	case 0xF701:
		return "ArrowDown"
	case 0xF702:
		return "ArrowLeft"
	case 0xF703:
		return "ArrowRight"
	case 0xF704:
		return "Home"
	case 0xF705:
		return "End"
	case keyPageUp:
		return "PageUp"
	case keyPageDown:
		return "PageDown"
	case 0x7f, '\b':
		return "Backspace"
	case 0xF728:
		return "Delete"
	case 0x1b:
		return "Escape"
	case ' ':
		return " "
	default:
		return string(key)
	}
}

func modifierKeyForCode(keyCode uint16) (string, string, bool) {
	switch surface.MacKeyCodeToUIEventsCode(keyCode) {
	case "ShiftLeft":
		return "Shift", "ShiftLeft", true
	case "ShiftRight":
		return "Shift", "ShiftRight", true
	case "ControlLeft":
		return "Control", "ControlLeft", true
	case "ControlRight":
		return "Control", "ControlRight", true
	case "AltLeft":
		return "Alt", "AltLeft", true
	case "AltRight":
		return "Alt", "AltRight", true
	case "MetaLeft":
		return "Meta", "MetaLeft", true
	case "MetaRight":
		return "Meta", "MetaRight", true
	}
	return "", "", false
}

func (f *framePath) pressModifierKey(key, code string, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	tab.Session().KeyDownCancelledWithCode(key, code, mods&surface.ModShift != 0, mods&surface.ModControl != 0, mods&surface.ModOption != 0, mods&surface.ModCommand != 0)
	return true
}

func (f *framePath) releaseModifierKey(key, code string, mods surface.KeyMod) bool {
	if f.tabMgr == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	sess := tab.Session()
	if !sess.HasKeyDown(code) {
		return false
	}
	sess.KeyUpWithCode(key, code, mods&surface.ModShift != 0, mods&surface.ModControl != 0, mods&surface.ModOption != 0, mods&surface.ModCommand != 0)
	return true
}

func (f *framePath) contentKeyAction(ev surface.Event) bool {
	if ev.IMEHandled && ev.KeyAction != surface.KeyRelease {
		return f.contentKeyIMEHandled(ev)
	}
	if ev.Key == 0 {
		if key, code, ok := modifierKeyForCode(ev.KeyCode); ok {
			if ev.KeyAction == surface.KeyRelease {
				return f.releaseModifierKey(key, code, ev.Mods)
			}
			return f.pressModifierKey(key, code, ev.Mods)
		}
	}
	if ev.KeyAction == surface.KeyRelease {
		return f.releaseContentKey(ev.Key, ev.Mods)
	}
	return f.contentKey(ev.Key, ev.Mods)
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
	if tab == nil || tab.Session() == nil {
		return false
	}

	sess := tab.Session()
	shift := mods&surface.ModShift != 0
	ctrl := mods&surface.ModControl != 0
	alt := mods&surface.ModOption != 0
	meta := mods&surface.ModCommand != 0
	cmd := ctrl || meta
	keyName := contentKeyName(key)
	if !cmd {
		focused := sess.Focused()
		enter := key == '\r' || key == '\n'
		space := key == ' '
		if focused != nil && (enter && engine.IsActivatable(focused) || space && engine.IsSpaceActivatable(focused)) {
			sess.SetUserActivation(true)
			sess.KeyDown(keyName, shift, ctrl, alt, meta)
			sess.SetUserActivation(false)
			if sess.HasHeldKey(keyName) && !sess.HeldKeyPrevented(keyName) {
				f.refreshActiveContent()
			}
			return true
		}
	}
	if key == '\t' && !cmd {
		oldFocus := sess.Focused()
		sess.PressKey("Tab", shift, ctrl, alt, meta)
		focusChanged := sess.Focused() != oldFocus
		observesFocus := sess.HasPseudoClassRule("focus") || sess.HasPseudoClassRule("focus-within") || sess.HasPseudoClassRule("focus-visible")
		if focusChanged && observesFocus && !sess.CanDeferControlEditReflow() {
			if err := sess.RestyleAndReflow(float32(f.contentWidth())); err != nil {
				fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
			}
		} else {
			f.reflowAfterControlEdit(tab)
		}
		f.repaintTab(tab, frame.Rect{})
		return true
	}
	if sess.KeyDownCancelled(keyName, shift, ctrl, alt, meta) {
		return true
	}
	if sess.Composing() {
		switch keyName {
		case "Enter", "Backspace", "Delete", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End":
			return true
		}
	}
	if !cmd && f.mediaKey(tab, key) {
		return true
	}
	if !cmd && shift && !sess.FocusedEditable() && sess.FocusedSelect() == nil {
		if f.extendDocumentSelection(tab, key) {
			return true
		}
	}
	if !cmd && !sess.FocusedEditable() && sess.FocusedSelect() == nil {
		if f.scrollContentKey(tab, key, shift) {
			return true
		}
	} else if !cmd && (key == keyPageUp || key == keyPageDown) {
		focused := sess.Focused()
		if focused == nil || focused.Data != "input" || !strings.EqualFold(focused.GetAttribute("type"), "range") {
			return true
		}
	}
	if !cmd && !sess.FocusedEditable() && sess.FocusedSelect() == nil {
		switch key {
		case 0xF700, 0xF701, 0xF702, 0xF703:
			if sess.KeyDefaultAction(keyName, shift) {
				f.repaintTab(tab, frame.Rect{})
				return true
			}
			if f.scrollContentArrow(tab, key) {
				return true
			}
		}
	}

	if tab.Session().Focused() == nil {
		if cmd && (key == 'a' || key == 'A') {
			if tab.Session().SelectAll() {
				f.repaintTab(tab, frame.Rect{})
				return true
			}
		}
		return false
	}

	if cmd {
		switch key {
		case 'v', 'V':
			if tab.Session().FocusedEditable() {
				if cb := platform.NewClipboard(); cb != nil {
					clipText := cb.Read()
					clipHTML := ""
					if rich, ok := cb.(interface{ ReadHTML() string }); ok {
						clipHTML = rich.ReadHTML()
					}
					if clipText != "" || clipHTML != "" {
						if tab.Session().PasteData(clipText, clipHTML) {
							f.reflowAfterControlEdit(tab)
							f.repaintTab(tab, frame.Rect{})
							return true
						}
					}
				}
			}
		case 'a', 'A':
			if tab.Session().SelectAllInFocus() {
				f.repaintTab(tab, frame.Rect{})
				return true
			}
		case 'c', 'C':
			if cb := platform.NewClipboard(); cb != nil {
				if txt, html := tab.Session().CopySelectionData(); txt != "" || html != "" {
					if rich, ok := cb.(interface{ WriteRich(string, string) }); ok {
						rich.WriteRich(txt, html)
					} else {
						cb.Write(txt)
					}
					return true
				}
			}
		case 'x', 'X':
			if cb := platform.NewClipboard(); cb != nil {
				if txt, html, changed := tab.Session().CutSelectionData(); txt != "" || html != "" || changed {
					if txt != "" || html != "" {
						if rich, ok := cb.(interface{ WriteRich(string, string) }); ok {
							rich.WriteRich(txt, html)
						} else {
							cb.Write(txt)
						}
					}
					if changed {
						f.reflowAfterControlEdit(tab)
					}
					f.repaintTab(tab, frame.Rect{})
					return true
				}
			}
		}
		return false
	}

	var action engine.EditAction
	switch {
	case key == 0xF702:
		action = engine.EditLeft
	case key == 0xF703:
		action = engine.EditRight
	case key == 0xF700:
		action = engine.EditUp
	case key == 0xF701:
		action = engine.EditDown
	case key == 0xF704:
		action = engine.EditHome
	case key == 0xF705:
		action = engine.EditEnd
	case key == keyPageUp:
		action = engine.EditPageUp
	case key == keyPageDown:
		action = engine.EditPageDown
	case key == 0x7f || key == '\b':
		action = engine.EditBackspace
	case key == 0xF728:
		action = engine.EditDelete
	case key == '\r' || key == '\n':
		action = engine.EditEnter
	case key == 0x1b:
		action = engine.EditEscape
	case key >= 0x20:
		action = engine.EditRune
	default:
		return false
	}

	sess = tab.Session()
	if sess.FocusedSelect() != nil && sess.MoveSelect(action) {
		f.reflowAfterControlEdit(tab)
		f.repaintTab(tab, frame.Rect{})
		return true
	}

	if sess.KeyPressCancelled(keyName, shift, ctrl, alt, meta) {
		return true
	}
	changed := tab.Session().EditWithShift(action, key, mods&surface.ModShift != 0)
	if f.drainSessionNavigation(tab) {
		return true
	}
	if changed {
		if action == engine.EditEscape {
			f.setWindowIME(false)
		}
		f.reflowAfterControlEdit(tab)
	}
	f.repaintTab(tab, frame.Rect{})
	return true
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
	keyName := contentKeyName(key)
	if !sess.HasKeyDown(keyName) {
		return false
	}
	shift := mods&surface.ModShift != 0
	ctrl := mods&surface.ModControl != 0
	alt := mods&surface.ModOption != 0
	meta := mods&surface.ModCommand != 0
	prevented := sess.HeldKeyPrevented(keyName)
	held := sess.HasHeldKey(keyName)
	focused := sess.Focused()
	enter := key == '\r' || key == '\n'
	activated := false
	if held {
		sess.SetUserActivation(true)
		activated = sess.KeyUp(keyName, shift, ctrl, alt, meta)
		sess.SetUserActivation(false)
	} else {
		activated = sess.KeyUp(keyName, shift, ctrl, alt, meta)
	}
	if !activated {
		if held && !prevented {
			f.refreshActiveContent()
		}
		return true
	}
	return f.finishKeyActivation(tab, focused, enter)
}

func (f *framePath) finishKeyActivation(tab *tabs.Tab, focused *dom.Node, enter bool) bool {
	sess := tab.Session()
	if sess == nil {
		return false
	}
	if enter && focused != nil && focused.Data == "a" {
		if href := focused.GetAttribute("href"); href != "" {
			f.handleLinkClick(href)
			return true
		}
	}
	if f.serviceFilePicker(tab) {
		return true
	}
	if f.drainSessionNavigation(tab) {
		return true
	}
	f.reflowAfterControlChange(tab)
	return true
}

func scrollScreenHeight(h int32) int32 {
	page := h * 9 / 10
	if page < 1 {
		page = 1
	}
	return page
}

func (f *framePath) scrollContentKey(tab *tabs.Tab, key rune, shift bool) bool {
	if f.sched == nil || tab == nil || tab.Layer() == nil {
		return false
	}
	vp := f.sched.Viewport()
	page := scrollScreenHeight(vp.Size.H)
	switch key {
	case ' ':
		if shift {
			return f.scrollContentTo(tab, vp, vp.Offset.Y-page)
		}
		return f.scrollContentTo(tab, vp, vp.Offset.Y+page)
	case keyPageUp:
		return f.scrollContentTo(tab, vp, vp.Offset.Y-page)
	case keyPageDown:
		return f.scrollContentTo(tab, vp, vp.Offset.Y+page)
	case 0xF704:
		return f.scrollContentTo(tab, vp, 0)
	case 0xF705:
		return f.scrollContentTo(tab, vp, tab.Layer().Bounds.Y1-vp.Size.H)
	default:
		return false
	}
}

func (f *framePath) scrollContentArrow(tab *tabs.Tab, key rune) bool {
	if f.sched == nil || tab == nil || tab.Layer() == nil {
		return false
	}
	vp := f.sched.Viewport()
	step := int32(math.Round(40 * f.scrollScale()))
	if step < 1 {
		step = 1
	}
	switch key {
	case 0xF700:
		return f.scrollContentToXY(tab, vp, vp.Offset.X, vp.Offset.Y-step)
	case 0xF701:
		return f.scrollContentToXY(tab, vp, vp.Offset.X, vp.Offset.Y+step)
	case 0xF702:
		return f.scrollContentToXY(tab, vp, vp.Offset.X-step, vp.Offset.Y)
	case 0xF703:
		return f.scrollContentToXY(tab, vp, vp.Offset.X+step, vp.Offset.Y)
	default:
		return false
	}
}

func (f *framePath) scrollContentTo(tab *tabs.Tab, vp frame.Viewport, y int32) bool {
	return f.scrollContentToXY(tab, vp, vp.Offset.X, y)
}

func (f *framePath) scrollContentToXY(tab *tabs.Tab, vp frame.Viewport, x, y int32) bool {
	if tab == nil || tab.Layer() == nil || f.sched == nil {
		return false
	}
	bounds := tab.Layer().Bounds
	maxX := bounds.X1 - vp.Size.W
	if maxX < 0 {
		maxX = 0
	}
	if x < 0 {
		x = 0
	} else if x > maxX {
		x = maxX
	}
	maxY := bounds.Y1 - vp.Size.H
	if maxY < 0 {
		maxY = 0
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	if vp.Offset.X != x || vp.Offset.Y != y {
		vp.Offset.X = x
		vp.Offset.Y = y
		f.sched.SetViewport(vp)
		tab.SetScrollX(x)
		tab.SetScrollY(y)
		if sess := tab.Session(); sess != nil {
			f.syncSessionScroll(sess, vp.Offset)
		}
		f.publishAccessibility()
	}
	return true
}

func (f *framePath) handleContentScroll(ev surface.Event) bool {
	if f.tabMgr == nil || f.sched == nil {
		return false
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return false
	}
	sess := tab.Session()
	docX, docY := f.docPoint(ev.Pos.X, ev.Pos.Y)
	scale := f.scrollScale()
	dx := float64(ev.Delta.X) / scale
	dy := float64(ev.Delta.Y) / scale
	remX, remY, innerScrolled, prevented := sess.HandleWheel(docX, docY, dx, dy)
	if innerScrolled {
		f.repaintTab(tab, frame.Rect{})
	}
	if prevented || (remX == 0 && remY == 0) {
		return true
	}
	if remX != dx || remY != dy {
		_ = f.sched.SubmitScroll(frame.Point{
			X: int32(math.Round(remX * scale)),
			Y: int32(math.Round(remY * scale)),
		}, ev.At)
		return true
	}
	return false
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
	targetURL := resolveHref(tab.URL(), sub.Action)
	if targetURL == "" {
		targetURL = tab.URL()
	}
	method := strings.ToUpper(sub.Method)
	source := tab
	target := strings.TrimSpace(sub.Target)
	if target != "" && !strings.EqualFold(target, "_self") && !strings.EqualFold(target, "_parent") && !strings.EqualFold(target, "_top") {
		name := target
		if strings.EqualFold(name, "_blank") {
			name = ""
		}
		if existing := f.findNamedTab(name); existing != nil {
			f.switchTab(existing.ID())
			tab = existing
		} else {
			f.newTab()
			next := f.tabMgr.Active()
			if next == nil || next == tab {
				return
			}
			next.SetName(name)
			tab = next
		}
	}
	if method == "" || method == "GET" {
		if sub.Encoded != "" {
			if strings.Contains(targetURL, "?") {
				targetURL = targetURL + "&" + sub.Encoded
			} else {
				targetURL = targetURL + "?" + sub.Encoded
			}
		}
		f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(source, targetURL))
	} else if method == "POST" {
		contentType := sub.Enctype
		if contentType == "" {
			contentType = "application/x-www-form-urlencoded"
		}
		f.navigateTabRequestWithTrust(targetURL, history.TransitionLink, navRequest{
			Method:      "POST",
			ContentType: contentType,
			Body:        sub.Encoded,
		}, f.navigationTrustForTarget(source, targetURL))
	}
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
	linkURL := tab.Session().HitTestLink(docX, docY)
	if linkURL != "" {
		linkURL = resolveHref(tab.URL(), linkURL)
	}
	imageURL := tab.Session().HitTestImage(docX, docY)
	if imageURL != "" {
		imageURL = resolveHref(tab.URL(), imageURL)
	}
	selText := tab.Session().SelectionText()
	isEditable := tab.Session().FocusedEditable()
	focusedText := tab.Session().FocusedText()
	_, _, canBack := tab.History().PeekBack()
	_, _, canForward := tab.History().PeekForward()

	items := BuildContextMenuItems(linkURL, imageURL, selText, focusedText, isEditable, canBack, canForward)
	winW := int32(f.contentWidth()) * cw.sc()
	winH := int32(f.contentHeight()) * cw.sc()
	cw.extentMu.Lock()
	chrome, out := cw.chromeBitmap, cw.outBitmap
	cw.extentMu.Unlock()
	if chrome != nil {
		winW = int32(chrome.W)
	}
	if out != nil {
		winH = int32(out.H)
	}
	cw.contextMenu.Show(winX, winY, winW, winH, items, cw.sc())
}

func (f *framePath) handleContextMenuAction(action, data string) {
	switch action {
	case "open_new_tab":
		trust := untrustedNavigation
		if tab := f.tabMgr.Active(); tab != nil {
			trust = f.navigationTrustForTarget(tab, data)
		}
		f.newTab()
		if data != "" {
			f.navigateTabTransitionWithTrust(data, history.TransitionTyped, trust)
		}
	case "copy_link", "copy_image":
		if cb := platform.NewClipboard(); cb != nil {
			cb.Write(data)
		}
	case "open_image_tab":
		trust := untrustedNavigation
		if tab := f.tabMgr.Active(); tab != nil {
			trust = f.navigationTrustForTarget(tab, data)
		}
		f.newTab()
		if data != "" {
			f.navigateTabTransitionWithTrust(data, history.TransitionTyped, trust)
		}
	case "copy":
		if data != "" {
			if cb := platform.NewClipboard(); cb != nil {
				cb.Write(data)
			}
		} else {
			f.copySelection()
		}
	case "cut":
		if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
			txt := tab.Session().FocusedText()
			if cb := platform.NewClipboard(); cb != nil {
				cb.Write(txt)
			}
			tab.Session().SelectAllControl()
			tab.Session().InsertText("")
			f.repaintTab(tab, frame.Rect{})
		}
	case "paste":
		if cb := platform.NewClipboard(); cb != nil {
			if text := cb.Read(); text != "" {
				if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
					if tab.Session().InsertText(text) {
						if err := tab.Session().Reflow(float32(f.contentWidth())); err != nil {
							fmt.Fprintln(os.Stderr, "goosie: reflow:", err)
						}
					}
					f.repaintTab(tab, frame.Rect{})
				}
			}
		}
	case "select_all":
		if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
			if tab.Session().FocusedEditable() {
				tab.Session().SelectAllControl()
			} else {
				tab.Session().SelectAll()
			}
			f.repaintTab(tab, frame.Rect{})
		}
	case "search_google":
		if data != "" {
			searchURL := "https://www.google.com/search?q=" + url.QueryEscape(data)
			f.navigateTab(searchURL)
		}
	case "back":
		f.traverseTab(-1)
	case "forward":
		f.traverseTab(1)
	case "reload":
		f.reloadTab()
	case "view_source":
		f.viewSourceCurrentTab()
	case "inspect":
		f.navigateTab("goosie://inspect")
	case "bookmarks":
		f.navigateTab("goosie://bookmarks")
	case "history":
		f.navigateTab("goosie://history")
	case "downloads":
		f.navigateTab("goosie://downloads")
	case "settings":
		f.navigateTab("goosie://settings")
	case "print_pdf":
		f.printActiveTabToPDF()
	case "new_window":
		if f.newWindow != nil {
			f.newWindow()
		}
	}
}

func (f *framePath) viewSourceCurrentTab() {
	if f.tabMgr == nil {
		return
	}
	active := f.tabMgr.Active()
	if active == nil || active.URL() == "" {
		return
	}
	f.newTab()
	f.navigateTab(viewsource.WrapViewSourceURL(active.URL()))
}

func (f *framePath) printActiveTabToPDF() {
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	outPath := filepath.Join(f.downloadDirectory(), "print.pdf")
	if err := ExportSessionToPDF(tab.Session(), f.fonts, float32(f.config.dpr), outPath); err != nil {
		fmt.Fprintf(os.Stderr, "goosie: print to PDF error: %v\n", err)
		return
	}
	fmt.Printf("goosie: document printed to PDF at %s\n", outPath)
}

const (
	minZoom  = 0.25
	maxZoom  = 5.0
	zoomStep = 0.1
)

func clampZoom(z float64) float64 {
	if z < minZoom {
		return minZoom
	}
	if z > maxZoom {
		return maxZoom
	}
	return z
}

func (f *framePath) ZoomReset() {
	f.handleZoom(0)
}

func (f *framePath) ZoomPercent() string {
	return toolbar.FormatZoomPercent(f.zoom)
}

func (f *framePath) handleZoom(delta float64) {
	if f.zoom <= 0 || math.IsNaN(f.zoom) || math.IsInf(f.zoom, 0) {
		f.zoom = 1.0
	}
	switch {
	case delta == 0:
		f.zoom = 1.0
	case math.IsNaN(delta):
	default:
		f.zoom = clampZoom(f.zoom + delta)
	}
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
	if activation.href == "" {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil {
		return
	}
	targetURL := resolveHref(tab.URL(), activation.href)
	if targetURL == "" {
		return
	}
	if strings.EqualFold(activation.target, "_blank") || (activation.target != "" && !strings.HasPrefix(activation.target, "_")) {
		name := activation.target
		if strings.EqualFold(name, "_blank") || noOpenerRel(activation.rel) {
			name = ""
		}
		f.openLinkInNewTab(tab, targetURL, name)
		return
	}
	if activation.target == "" || strings.EqualFold(activation.target, "_self") ||
		strings.EqualFold(activation.target, "_parent") || strings.EqualFold(activation.target, "_top") {
		f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(tab, targetURL))
	}
}

func noOpenerRel(rel string) bool {
	for _, token := range strings.Fields(strings.ToLower(rel)) {
		if token == "noopener" || token == "noreferrer" {
			return true
		}
	}
	return false
}

func (f *framePath) findNamedTab(name string) *tabs.Tab {
	if name == "" || f.tabMgr == nil {
		return nil
	}
	for _, tab := range f.tabMgr.Tabs() {
		if tab.Name() == name {
			return tab
		}
	}
	return nil
}

func (f *framePath) openLinkInNewTab(source *tabs.Tab, targetURL, name string) {
	if f.tabMgr == nil {
		return
	}
	if existing := f.findNamedTab(name); existing != nil {
		f.switchTab(existing.ID())
		f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(existing, targetURL))
		return
	}
	f.newTab()
	active := f.tabMgr.Active()
	if active == nil || active == source {
		return
	}
	active.SetName(name)
	f.navigateTabTransitionWithTrust(targetURL, history.TransitionLink, f.navigationTrustForTarget(source, targetURL))
}

func (f *framePath) openLinkInBackgroundTab(source *tabs.Tab, targetURL string) {
	if f.tabMgr == nil {
		return
	}
	var tab *tabs.Tab
	if source.Incognito() {
		tab = f.tabMgr.NewIncognitoTab()
	} else {
		tab = f.tabMgr.NewTab()
	}
	_, layer := blankLayer(f.devSize())
	tab.SetLayer(layer)
	tab.SetBGColor(frame.RGB(255, 255, 255))
	f.navigateSpecificTabRequestWithTrustAndHistoryMode(tab, targetURL, history.TransitionLink, navRequest{}, f.navigationTrustForTarget(source, targetURL), false, false)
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
	if f.toolbar == nil {
		return
	}
	f.findQuery = query
	f.findMatches = nil
	f.findIdx = 0
	f.toolbar.ResetFindCounts()
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	sess := tab.Session()
	f.findSignature = findSignatureOf(sess)
	if strings.TrimSpace(query) == "" {
		sess.ClearFind()
		f.repaintTab(tab, frame.Rect{})
		return
	}
	f.findMatches = sess.Find(query)
	f.toolbar.SetFindResult(len(f.findMatches), 0)
	if len(f.findMatches) == 0 {
		sess.SetFindActive(-1)
	} else {
		sess.SetFindActive(0)
		f.scrollToMatchLocked(0)
	}
	f.repaintTab(tab, frame.Rect{})
}

type findSignature struct {
	styleResolves uint64
	layoutBuilds  uint64
}

func findSignatureOf(sess *engine.Session) findSignature {
	wc := sess.WorkCounts()
	return findSignature{styleResolves: wc.StyleResolves, layoutBuilds: wc.LayoutBuilds}
}

func (f *framePath) refreshFind() {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	if f.toolbar == nil || strings.TrimSpace(f.findQuery) == "" {
		return
	}
	active, _, idx := f.toolbar.FindCounts()
	if !active {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	sess := tab.Session()
	sig := findSignatureOf(sess)
	if sig == f.findSignature {
		return
	}
	f.findSignature = sig
	matches := sess.Find(f.findQuery)
	f.findMatches = matches
	if len(matches) == 0 {
		f.findIdx = 0
		f.toolbar.SetFindResult(0, 0)
		sess.SetFindActive(-1)
		f.repaintTab(tab, frame.Rect{})
		return
	}
	if idx < 0 {
		idx = 0
	} else if idx >= len(matches) {
		idx = len(matches) - 1
	}
	f.findIdx = idx
	f.toolbar.SetFindResult(len(matches), idx)
	sess.SetFindActive(idx)
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) findStep(backward bool) {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	if len(f.findMatches) == 0 {
		return
	}
	if backward {
		f.findIdx--
		if f.findIdx < 0 {
			f.findIdx = len(f.findMatches) - 1
		}
	} else {
		f.findIdx++
		if f.findIdx >= len(f.findMatches) {
			f.findIdx = 0
		}
	}
	f.toolbar.SetFindResult(len(f.findMatches), f.findIdx)
	f.scrollToMatchLocked(f.findIdx)
	if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
		tab.Session().SetFindActive(f.findIdx)
		f.repaintTab(tab, frame.Rect{})
	}
}

func (f *framePath) scrollToMatchLocked(idx int) {
	if idx < 0 || idx >= len(f.findMatches) {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || f.sched == nil {
		return
	}
	m := f.findMatches[idx]
	effectiveDPR := float32(f.config.dpr) * float32(f.zoom)
	size := f.devSize()
	y := int32(m.Y0*effectiveDPR) - size.H/4
	maxY := int32(0)
	if layer := tab.Layer(); layer != nil {
		maxY = layer.Bounds.Y1 - size.H
	}
	if maxY < 0 {
		maxY = 0
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	vp := f.sched.Viewport()
	if vp.Offset.Y == y && vp.Size == size {
		return
	}
	vp.Offset.Y = y
	vp.Size = size
	f.sched.SetViewport(vp)
	tab.SetScrollY(y)
	if sess := tab.Session(); sess != nil {
		f.syncSessionScroll(sess, frame.Point{X: vp.Offset.X, Y: y})
	}
	f.publishAccessibility()
}

func (f *framePath) closeFind() {
	f.findMu.Lock()
	defer f.findMu.Unlock()
	f.findMatches = nil
	f.findIdx = 0
	f.findQuery = ""
	f.findSignature = findSignature{}
	if f.tabMgr != nil {
		if tab := f.tabMgr.Active(); tab != nil && tab.Session() != nil {
			tab.Session().ClearFind()
		}
	}
	if f.toolbar == nil {
		return
	}
	f.toolbar.ResetFindCounts()
	if active, _, _ := f.toolbar.FindCounts(); active {
		f.toolbar.CloseFind()
	}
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
	f.closeFind()
	f.setWindowIME(false)
	f.scrollMu.Lock()
	cur := f.tabMgr.Active()
	if cur != nil && f.sched != nil {
		cur.SetScrollY(f.sched.ScrollOffset().Y)
	}
	f.tabMgr.SwitchTo(id)
	newTab := f.tabMgr.Active()
	if newTab != nil && f.sched != nil {
		f.sched.SetViewport(frame.Viewport{
			Offset: frame.Point{Y: newTab.ScrollY()},
			Size:   f.devSize(),
		})
	}
	f.scrollMu.Unlock()
	if cur != nil {
		f.pauseMedia(cur)
	}
	if newTab == nil {
		return
	}
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
	if newTab.Layer() != nil {
		f.sched.SetPlan(frame.FramePlan{
			Serial:     newTab.Nav.Serial,
			Layers:     []*frame.Layer{newTab.Layer()},
			Background: newTab.BGColor(),
		})
	}
	f.publishAccessibility()
}

func (f *framePath) newTab() {
	if f.tabMgr == nil {
		return
	}
	f.closeFind()
	cur := f.tabMgr.Active()
	if cur != nil {
		cur.SetScrollY(f.sched.ScrollOffset().Y)
	}
	tab := f.tabMgr.NewTab()
	f.tabMgr.SwitchTo(tab.ID())
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
	_, layer := blankLayer(f.devSize())
	tab.SetLayer(layer)
	tab.SetBGColor(frame.RGB(255, 255, 255))
	f.sched.SetPlan(frame.FramePlan{
		Serial:     tab.Nav.Serial,
		Layers:     []*frame.Layer{layer},
		Background: tab.BGColor(),
	})
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: 0},
		Size:   f.devSize(),
	})
	f.publishAccessibility()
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
	f.closeFind()
	if tab := f.tabMgr.TabByID(id); tab != nil {
		f.clearTrustedNavigationPrompt(id)
		f.dropResubmit(tab.ID())
		releaseTabState(tab)
	}
	f.tabMgr.CloseTab(id)
	if f.windowContexts != nil {
		f.windowContexts.removeTab(id)
	}
	f.showActiveTabAfterBatch()
}

func (f *framePath) closeOtherTabs(keepID uint64) {
	if f.tabMgr == nil {
		return
	}
	f.closeFind()
	for _, tab := range f.tabMgr.Tabs() {
		if tab.ID() == keepID || tab.Pinned() {
			continue
		}
		f.clearTrustedNavigationPrompt(tab.ID())
		f.dropResubmit(tab.ID())
		releaseTabState(tab)
	}
	removed := make([]uint64, 0, len(f.tabMgr.Tabs()))
	for _, tab := range f.tabMgr.Tabs() {
		if tab.ID() != keepID {
			removed = append(removed, tab.ID())
		}
	}
	f.tabMgr.CloseOtherTabs(keepID)
	if f.windowContexts != nil {
		for _, id := range removed {
			f.windowContexts.removeTab(id)
		}
	}
	f.showActiveTabAfterBatch()
}

func (f *framePath) closeTabsToRight(fromID uint64) {
	if f.tabMgr == nil {
		return
	}
	f.closeFind()
	tabList := f.tabMgr.Tabs()
	fromIdx := -1
	for i, tab := range tabList {
		if tab.ID() == fromID {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 {
		return
	}
	for _, tab := range tabList[fromIdx+1:] {
		if tab.Pinned() {
			continue
		}
		f.clearTrustedNavigationPrompt(tab.ID())
		f.dropResubmit(tab.ID())
		releaseTabState(tab)
	}
	removed := make([]uint64, 0, len(tabList))
	for _, tab := range tabList[fromIdx+1:] {
		if !tab.Pinned() {
			removed = append(removed, tab.ID())
		}
	}
	f.tabMgr.CloseTabsToRight(fromID)
	if f.windowContexts != nil {
		for _, id := range removed {
			f.windowContexts.removeTab(id)
		}
	}
	f.showActiveTabAfterBatch()
}

func (f *framePath) toggleTabPin(id uint64) {
	if f.tabMgr == nil {
		return
	}
	f.tabMgr.TogglePin(id)
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
}

func (f *framePath) showActiveTabAfterBatch() {
	if f.tabMgr == nil || f.tabMgr.Count() == 0 {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil {
		return
	}
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
	if tab.Layer() != nil {
		f.sched.SetPlan(frame.FramePlan{
			Serial:     tab.Nav.Serial,
			Layers:     []*frame.Layer{tab.Layer()},
			Background: tab.BGColor(),
		})
	}
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: tab.ScrollY()},
		Size:   f.devSize(),
	})
	f.publishAccessibility()
}

func (f *framePath) handleTabContextMenuAction(action, data string) {
	switch action {
	case "tab_new":
		f.newTab()
		return
	case "tab_reopen":
		f.reopenTab()
		return
	}
	id, err := strconv.ParseUint(data, 10, 64)
	if err != nil || f.tabMgr == nil {
		return
	}
	switch action {
	case "tab_reload":
		if f.tabMgr.TabByID(id) != nil {
			f.switchTab(id)
			f.reloadTab()
		}
	case "tab_duplicate":
		if f.tabMgr.TabByID(id) != nil {
			f.switchTab(id)
			f.duplicateTab()
		}
	case "tab_toggle_pin":
		f.toggleTabPin(id)
	case "tab_close":
		f.closeTab(id)
	case "tab_close_others":
		f.closeOtherTabs(id)
	case "tab_close_right":
		f.closeTabsToRight(id)
	}
}

func (f *framePath) reopenTab() {
	if f.tabMgr == nil {
		return
	}
	f.closeFind()
	cur := f.tabMgr.Active()
	if cur != nil {
		cur.SetScrollY(f.sched.ScrollOffset().Y)
	}
	tab, ok := f.tabMgr.ReopenTab()
	if !ok || tab == nil {
		return
	}
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
	_, layer := blankLayer(f.devSize())
	tab.SetLayer(layer)
	tab.SetBGColor(frame.RGB(255, 255, 255))
	f.sched.SetPlan(frame.FramePlan{
		Serial:     tab.Nav.Serial,
		Layers:     []*frame.Layer{layer},
		Background: tab.BGColor(),
	})
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: tab.ScrollY()},
		Size:   f.devSize(),
	})
	f.publishAccessibility()
	if u := tab.URL(); u != "" {
		f.navigateTabNoHistory(u)
	}
}

func (f *framePath) duplicateTab() {
	if f.tabMgr == nil {
		return
	}
	f.closeFind()
	active := f.tabMgr.Active()
	if active == nil {
		return
	}
	active.SetScrollY(f.sched.ScrollOffset().Y)

	tab, ok := f.tabMgr.DuplicateTab(active.ID())
	if !ok || tab == nil {
		return
	}
	f.ensureActiveTabVisible()
	f.syncTabToToolbar()
	_, layer := blankLayer(f.devSize())
	tab.SetLayer(layer)
	tab.SetBGColor(frame.RGB(255, 255, 255))
	f.sched.SetPlan(frame.FramePlan{
		Serial:     tab.Nav.Serial,
		Layers:     []*frame.Layer{layer},
		Background: tab.BGColor(),
	})
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: tab.ScrollY()},
		Size:   f.devSize(),
	})
	f.publishAccessibility()
	if u := tab.URL(); u != "" {
		f.navigateTabNoHistory(u)
	}
}

func (f *framePath) toggleReaderMode() {
	if f.tabMgr == nil {
		return
	}
	active := f.tabMgr.Active()
	if active == nil {
		return
	}
	currURL := active.URL()
	if strings.HasPrefix(strings.ToLower(currURL), "goosie://reader") {
		if u, err := url.Parse(currURL); err == nil {
			if orig := u.Query().Get("url"); orig != "" {
				f.navigateTab(orig)
				return
			}
		}
		return
	}
	if currURL != "" && !strings.HasPrefix(strings.ToLower(currURL), "goosie://") {
		f.navigateTab("goosie://reader?url=" + url.QueryEscape(currURL))
	}
}
