package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

type EditAction uint8

const (
	EditRune EditAction = iota
	EditBackspace
	EditLeft
	EditRight
	EditUp
	EditDown
	EditHome
	EditEnd
	EditEnter
	EditEscape
	EditDelete
	EditPageUp
	EditPageDown
)

func controlEditable(n *dom.Node) bool {
	return n != nil && n.Element() &&
		(n.DataAtom == dom.AtomInput || n.DataAtom == dom.AtomTextarea)
}

func textSelectableControl(n *dom.Node) bool {
	if n == nil {
		return false
	}
	if n.DataAtom == dom.AtomTextarea {
		return true
	}
	if n.DataAtom != dom.AtomInput {
		return false
	}
	switch strings.ToLower(n.GetAttribute("type")) {
	case "email", "date", "month", "week", "time", "datetime-local", "number", "range", "color", "checkbox", "radio", "file", "hidden", "submit", "image", "reset", "button":
		return false
	default:
		return true
	}
}

func clickFocusable(n *dom.Node) bool {
	if n == nil || !n.Element() || dom.IsFormControlDisabled(n) {
		return false
	}
	return programmaticallyFocusable(n)
}

func (s *Session) controlAtMatching(x, y float32, admit func(*dom.Node) bool) *dom.Node {
	if s.Arena == nil {
		return nil
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		x0, y0, x1, y1 := obj.BorderRect()
		if x < x0 || x >= x1 || y < y0 || y >= y1 {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if admit(cur.Node) {
				return cur.Node
			}
		}
	}
	return nil
}

func (s *Session) controlAt(x, y float32) *dom.Node {
	return s.controlAtMatching(x, y, controlEditable)
}

func (s *Session) HasControlAt(x, y float32) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.controlAt(x, y) != nil
}

func (s *Session) FocusControl(x, y float32) bool {
	s.opMu.Lock()
	n := s.controlAtMatching(x, y, clickFocusable)
	if modal := topmostModalDialog(s.Doc); modal != nil && !nodeWithin(n, modal) {
		s.opMu.Unlock()
		return false
	}
	s.opMu.Unlock()
	changed := s.changeFocusedNode(n)
	s.opMu.Lock()
	caretChanged := false
	if s.focus == n {
		caretChanged = s.placeTextControlCaretLocked(n, x)
		if changed && !caretChanged && textSelectableControl(n) {
			s.syncControlSelectionLocked()
		}
	}
	s.opMu.Unlock()
	return changed || caretChanged
}

func (s *Session) PressFocusChanged() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.pressFocusChanged
}

func (s *Session) placeTextControlCaretLocked(n *dom.Node, x float32) bool {
	if n == nil || n.DataAtom != dom.AtomInput || !textSelectableControl(n) {
		return false
	}
	obj := s.objectFor(n)
	if obj == nil {
		return false
	}
	x0, _, _, _ := obj.ContentRect()
	runes := []rune(s.controlValue(n))
	fontSize := int32(16)
	var slot frame.FontSlot
	if obj.Style != nil {
		fontSize = int32(obj.Style.FontSize)
		slot = obj.Style.FontSlot()
	}
	if fontSize <= 0 {
		fontSize = 16
	}
	var pen int32
	caret := 0
	if x > x0 {
		rel := x - x0
		for i, r := range runes {
			advance := fontSize / 2 * 64
			if s.metrics != nil {
				advance = s.metrics.GlyphAdvanceFixed(fontSize, r, slot)
			}
			pen += advance
			if rel < float32((pen+32)>>6) {
				prev := pen - advance
				if rel >= float32((prev+advance/2+32)>>6) {
					caret = i + 1
				} else {
					caret = i
				}
				goto placed
			}
			caret = i + 1
		}
	}
placed:
	wasSelected := s.controlSelectionActive
	changed := caret != s.caret || wasSelected
	s.caret = caret
	s.controlSelectionActive = false
	s.controlSelectionAnchor = caret
	s.syncControlSelectionLocked()
	return changed
}

func (s *Session) SetKeyboardFocusModality(modality bool) {
	if s == nil {
		return
	}
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(modality)
	}
	s.opMu.Lock()
	s.keyboardFocusModality = modality
	if modality && s.focus != nil {
		css.SetFocusVisible(s.focus, true)
		if s.Styles != nil {
			s.focusStylePending = true
		}
	}
	s.opMu.Unlock()
}

func (s *Session) FocusNode(n *dom.Node) bool {
	return s.focusNode(n, true)
}

func (s *Session) RestoreFocusNode(n *dom.Node) bool {
	return s.focusNode(n, false)
}

func (s *Session) focusNode(n *dom.Node, scroll bool) bool {
	focusTarget := n
	if n != nil && n.ShadowRoot != nil && n.ShadowRoot.DelegatesFocus {
		if delegate := shadowFocusDelegate(n.ShadowRoot); delegate != nil {
			focusTarget = delegate
		}
	}
	if focusTarget != nil && focusTarget.CustomSubmitBehavior && s.customSubmitBehaviorDisabled(focusTarget) {
		return false
	}
	if !programmaticallyFocusable(focusTarget) && !(focusTarget != nil && focusTarget.Element() && focusTarget.Data == "dialog" && focusTarget.HasAttribute("open")) {
		return false
	}
	if focusTarget != nil && !focusTarget.IsConnected() {
		return false
	}
	if modal := topmostModalDialog(s.Doc); modal != nil && !nodeWithin(focusTarget, modal) && !(focusTarget != nil && s.Doc != nil && focusTarget == s.Doc.Body && modal.HasAttribute("inert")) {
		return false
	}
	if scroll {
		s.refreshLayoutForCSSOMRead()
	}
	changed := s.changeFocusedNode(focusTarget)
	s.opMu.Lock()
	rt := s.jsRT
	if changed && s.Styles != nil {
		s.focusStylePending = true
	}
	if changed && controlEditable(focusTarget) {
		s.syncControlSelectionLocked()
	}
	if changed && scroll {
		s.scrollFocusedNodeIntoViewLocked(focusTarget)
	}
	s.opMu.Unlock()
	if changed && rt != nil && dom.IsContentEditable(focusTarget) {
		rt.EnsureContentEditableSelection(focusTarget)
	}
	return changed
}

func (s *Session) customSubmitBehaviorDisabled(n *dom.Node) bool {
	if s == nil || n == nil {
		return false
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	return rt != nil && rt.SubmitBehaviorDisabled(n)
}

func (s *Session) fixupDisabledFocus() {
	s.opMu.Lock()
	focused := s.focus
	disabled := focused != nil && dom.IsFormControlDisabled(focused)
	s.opMu.Unlock()
	if disabled {
		s.BlurNode(focused)
	}
}

func (s *Session) fixupHiddenFocus() {
	s.opMu.Lock()
	focused := s.focus
	styles := s.Styles
	s.opMu.Unlock()
	if focused == nil || styles == nil {
		return
	}
	for current := focused; current != nil; current = current.Parent {
		if current.HasAttribute("inert") {
			s.BlurNode(focused)
			return
		}
		if cs := styles[current.ID]; cs != nil && cs.Display == style.DisplayNone {
			s.BlurNode(focused)
			return
		}
	}
}

func (s *Session) BlurNode(n *dom.Node) bool {
	s.opMu.Lock()
	focused := s.focus
	if n == nil || focused != n && !shadowTreeContains(n.ShadowRoot, focused) {
		s.opMu.Unlock()
		return false
	}
	s.opMu.Unlock()
	changed := s.changeFocusedNode(nil)
	s.opMu.Lock()
	if changed && s.Styles != nil {
		s.focusStylePending = true
	}
	s.opMu.Unlock()
	return changed
}

func shadowFocusDelegate(root *dom.ShadowRoot) *dom.Node {
	if root == nil || !root.DelegatesFocus {
		return nil
	}
	var find func(*dom.Node) *dom.Node
	find = func(node *dom.Node) *dom.Node {
		for current := node; current != nil; current = current.NextSibling {
			if current.Element() && programmaticallyFocusable(current) {
				return current
			}
			if current.ShadowRoot != nil && current.ShadowRoot.DelegatesFocus {
				if nested := shadowFocusDelegate(current.ShadowRoot); nested != nil {
					return nested
				}
			}
			if current.FirstChild != nil {
				if nested := find(current.FirstChild); nested != nil {
					return nested
				}
			}
		}
		return nil
	}
	return find(root.FirstChild)
}

func shadowTreeContains(root *dom.ShadowRoot, target *dom.Node) bool {
	if root == nil || target == nil {
		return false
	}
	var contains func(*dom.Node) bool
	contains = func(node *dom.Node) bool {
		for current := node; current != nil; current = current.NextSibling {
			if current == target {
				return true
			}
			if contains(current.FirstChild) {
				return true
			}
			if current.ShadowRoot != nil && contains(current.ShadowRoot.FirstChild) {
				return true
			}
		}
		return false
	}
	return contains(root.FirstChild)
}

func (s *Session) delegatesFocusHost(target *dom.Node) *dom.Node {
	if s.Doc == nil || target == nil {
		return nil
	}
	var find func(*dom.Node) *dom.Node
	find = func(node *dom.Node) *dom.Node {
		for current := node; current != nil; current = current.NextSibling {
			if current.ShadowRoot != nil && shadowTreeContains(current.ShadowRoot, target) {
				if nested := find(current.ShadowRoot.FirstChild); nested != nil {
					return nested
				}
				if current.ShadowRoot.DelegatesFocus {
					return current
				}
			}
			if nested := find(current.FirstChild); nested != nil {
				return nested
			}
		}
		return nil
	}
	return find(&s.Doc.Node)
}

func (s *Session) changeFocusedNode(n *dom.Node) bool {
	s.opMu.Lock()
	if n == s.focus {
		s.opMu.Unlock()
		return false
	}
	prev := s.focus
	if s.selectPopup != nil && s.selectPopup != n {
		s.selectPopup = nil
	}
	s.clearKeyboardActiveLocked()
	composing := s.imeComposing
	oldMarked := s.marked
	markedStart := s.markedOffset
	markedNode := s.markedNode
	markedHasNode := s.markedHasNode
	rt := s.jsRT
	if composing {
		s.imeComposing = false
		s.marked = ""
	}
	s.opMu.Unlock()
	if composing && controlEditable(prev) && oldMarked != "" {
		if rt != nil {
			rt.DispatchTrustedCompositionEvent(prev, "compositionupdate", "")
			empty := ""
			_ = rt.DispatchTrustedBeforeInputEvent(prev, &empty, "insertCompositionText", true, false)
		}
		s.opMu.Lock()
		if s.focus == prev {
			s.replaceControlCompositionLocked(prev, markedStart, oldMarked, "")
		}
		s.opMu.Unlock()
		if rt != nil {
			rt.DispatchTrustedInput(prev, nil, "insertCompositionText", true)
		}
	}
	if composing && dom.IsContentEditable(prev) && oldMarked != "" && markedHasNode && rt != nil {
		rt.DispatchTrustedCompositionEvent(prev, "compositionupdate", "")
		empty := ""
		_ = rt.DispatchTrustedBeforeInputEvent(prev, &empty, "insertCompositionText", true, false)
		if rt.ReplaceCompositionText(prev, markedNode, markedStart, oldMarked, "") {
			rt.DispatchTrustedInput(prev, nil, "insertCompositionText", true)
		}
	}
	if composing && prev != nil && rt != nil {
		rt.DispatchTrustedCompositionEvent(prev, "compositionend", "")
	}
	s.opMu.Lock()
	if s.focus != prev || n == s.focus {
		s.opMu.Unlock()
		return false
	}
	blurEvents, focusEvents := s.setFocusedNodeLocked(n)
	s.opMu.Unlock()
	s.dispatchFocusEvents(blurEvents, focusEvents, n)
	return true
}

type trustedEvent struct {
	target *dom.Node
	event  *dom.Event
}

func dispatchTrustedEvents(events []trustedEvent) {
	for _, e := range events {
		dom.DispatchEvent(e.target, e.event)
	}
}

func (s *Session) dispatchFocusEvents(blurEvents, focusEvents []trustedEvent, n *dom.Node) {
	s.dispatchFocusEventList(blurEvents)
	s.opMu.Lock()
	still := s.focus == n
	s.opMu.Unlock()
	if still {
		s.dispatchFocusEventList(focusEvents)
	}
}

func (s *Session) dispatchFocusEventList(events []trustedEvent) {
	for _, e := range events {
		if s.jsRT != nil {
			s.jsRT.DispatchTrustedEvent(e.target, e.event)
			continue
		}
		dom.DispatchEvent(e.target, e.event)
	}
}

func (s *Session) setFocusedNodeUnlocked(n *dom.Node) bool {
	s.opMu.Lock()
	if n == s.focus {
		s.opMu.Unlock()
		return false
	}
	blurEvents, focusEvents := s.setFocusedNodeLocked(n)
	s.opMu.Unlock()
	s.dispatchFocusEvents(blurEvents, focusEvents, n)
	return true
}

func (s *Session) setFocusedNodeLocked(n *dom.Node) ([]trustedEvent, []trustedEvent) {
	prev := s.focus
	blurEvents := s.focusBlurEventsLocked(n)
	focusEvents := s.applyFocusLocked(n, prev)
	if s.Styles != nil {
		s.focusStylePending = true
	}
	return blurEvents, focusEvents
}

func (s *Session) focusBlurEventsLocked(related *dom.Node) []trustedEvent {
	prev := s.focus
	if prev == nil {
		return nil
	}
	var events []trustedEvent
	s.noteControlBlur(prev)
	s.segmentedFocus = nil
	previousHost := s.delegatesFocusHost(prev)
	css.SetFocus(prev, false)
	css.SetFocusVisible(prev, false)
	if previousHost != nil {
		css.SetFocusHost(previousHost, false)
	}
	events = append(events, trustedEvent{prev, dom.NewTrustedFocusEvent("blur", false, false, related)})
	if previousHost != nil {
		events = append(events, trustedEvent{previousHost, dom.NewTrustedFocusEvent("blur", false, false, related)})
	}
	events = append(events, trustedEvent{prev, dom.NewTrustedFocusEvent("focusout", true, false, related)})
	if previousHost != nil {
		events = append(events, trustedEvent{previousHost, dom.NewTrustedFocusEvent("focusout", true, false, related)})
	}
	if controlEditable(prev) && s.focusUserChanged && s.controlValue(prev) != s.focusValue {
		events = append(events, trustedEvent{prev, dom.NewTrustedEvent("change", true, true)})
	}
	return events
}

func (s *Session) applyFocusLocked(n, related *dom.Node) []trustedEvent {
	if n != nil {
		s.focusTabAfter = nil
		s.focusTabBefore = nil
	}
	s.focus = n
	s.focusState.Store(n)
	s.marked = ""
	s.markedHasNode = false
	s.imeComposing = false
	s.controlSelectionActive = false
	s.focusUserChanged = false
	if controlEditable(n) {
		s.caret = len([]rune(s.controlValue(n)))
		s.controlSelectionAnchor = s.caret
		s.focusValue = s.controlValue(n)
	} else {
		s.caret = 0
		s.controlSelectionAnchor = 0
		s.focusValue = ""
	}
	s.segmentedFocus = newSegmentedInputState(n, segmentedInputType(n))
	if n == nil {
		return nil
	}
	nextHost := s.delegatesFocusHost(n)
	modality := s.keyboardFocusModality
	if s.jsRT != nil {
		modality = s.jsRT.KeyboardModality()
	}
	visible := modality || focusVisibleByDefault(n)
	css.SetFocus(n, true)
	css.SetFocusVisible(n, visible)
	events := []trustedEvent{{n, dom.NewTrustedFocusEvent("focus", false, false, related)}}
	if nextHost != nil {
		css.SetFocusHost(nextHost, true)
		events = append(events, trustedEvent{nextHost, dom.NewTrustedFocusEvent("focus", false, false, related)})
	}
	events = append(events, trustedEvent{n, dom.NewTrustedFocusEvent("focusin", true, false, related)})
	if nextHost != nil {
		events = append(events, trustedEvent{nextHost, dom.NewTrustedFocusEvent("focusin", true, false, related)})
	}
	return events
}

func focusVisibleByDefault(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if n.DataAtom == dom.AtomTextarea {
		return true
	}
	if n.DataAtom == dom.AtomInput {
		inputType := strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
		if inputType == "" {
			inputType = "text"
		}
		switch inputType {
		case "hidden", "checkbox", "radio", "button", "submit", "reset", "image", "file", "range", "color":
			return false
		}
		return true
	}
	if n.Data == "select" {
		return true
	}
	if dom.IsContentEditable(n) {
		return true
	}
	return false
}

func programmaticallyFocusable(n *dom.Node) bool {
	if n == nil || !n.Element() || dom.IsFormControlDisabled(n) {
		return false
	}
	if dom.IsContentEditable(n) {
		return true
	}
	if n.HasAttribute("tabindex") {
		_, err := strconv.Atoi(strings.TrimSpace(n.GetAttribute("tabindex")))
		return err == nil
	}
	if n.CustomSubmitBehavior {
		return true
	}
	switch n.Data {
	case "input":
		return strings.ToLower(n.GetAttribute("type")) != "hidden"
	case "textarea", "select", "button", "summary":
		return true
	case "a", "area":
		return n.HasAttribute("href")
	case "iframe", "object":
		return true
	default:
		return false
	}
}

func (s *Session) focusDetachedLocked() bool {
	if s.focus == nil || s.Doc == nil {
		return false
	}
	for current := s.focus; current != nil; current = current.Parent {
		if current == &s.Doc.Node {
			return false
		}
	}
	return true
}

func (s *Session) focusRemovalFixup(removed *dom.Node) {
	if removed == nil {
		return
	}
	s.opMu.Lock()
	focused := s.focus
	if focused != nil && s.Doc != nil {
		withinRemoved := false
		for current := focused; current != nil; current = current.Parent {
			if current == removed {
				withinRemoved = true
				break
			}
		}
		if withinRemoved {
			positions := focusTreePositions(s.Doc)
			if at, ok := positions[focused]; ok {
				s.focusTabAfter = nil
				s.focusTabBefore = nil
				for _, control := range tabbableControls(s.Doc) {
					position, found := positions[control]
					if !found {
						continue
					}
					if position > at && s.focusTabAfter == nil {
						s.focusTabAfter = control
					}
					if position < at {
						s.focusTabBefore = control
					}
				}
			}
		}
	}
	s.opMu.Unlock()
	if focused == nil {
		return
	}
	for current := focused; current != nil; current = current.Parent {
		if current == removed {
			s.setFocusedNodeUnlocked(nil)
			if s.Doc != nil {
				s.Doc.FullStyleDirty = true
			}
			s.styleDirty.Store(true)
			s.layoutDirty.Store(true)
			return
		}
	}
}

func (s *Session) clearDetachedFocus() {
	s.opMu.Lock()
	detached := s.focusDetachedLocked()
	s.opMu.Unlock()
	if detached {
		s.setFocusedNodeUnlocked(nil)
		if s.Doc != nil {
			s.Doc.FullStyleDirty = true
		}
		s.styleDirty.Store(true)
		s.layoutDirty.Store(true)
	}
}

func (s *Session) Focused() *dom.Node {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.focus
}

func (s *Session) objectFor(n *dom.Node) *layout.Object {
	if s.Arena == nil || n == nil {
		return nil
	}
	for i := range s.Arena.Objects {
		if s.Arena.Objects[i].Node == n {
			return &s.Arena.Objects[i]
		}
	}
	return nil
}
