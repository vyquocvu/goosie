package engine

import (
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (s *Session) ClickAt(x, y float32) bool {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	s.dismissValidationBubble()
	var dismissedPopup *dom.Node
	if open := s.selectPopupNode(); open != nil {
		if s.clickSelectPopup(x, y) {
			return true
		}
		dismissedPopup = open
	}
	hitNode := s.nodeAt(x, y)
	dismissed := s.dismissAutoPopoversExcept(hitNode)
	if hitNode != nil && !hitNode.Element() {
		for hitNode != nil && !hitNode.Element() {
			hitNode = hitNode.Parent
		}
	}
	count := s.nextPressCount(hitNode, x, y)
	disabled := disabledFormControlAt(hitNode)
	captured := (*dom.Node)(nil)
	if hitNode != nil {
		captured = s.dispatchPointerSequence(hitNode, x, y, disabled != nil, count)
	}
	clickNode := hitNode
	if captured != nil {
		clickNode = captured
	}
	if disabled != nil {
		return dismissed || dismissedPopup != nil
	}
	if isRangeInput(hitNode) && !dom.IsFormControlDisabled(hitNode) {
		if s.jsRT != nil {
			s.jsRT.SetTransientUserActivation(true)
		}
		click := newPointerClickEvent(x, y, count)
		if !dom.DispatchEvent(clickNode, click) {
			return true
		}
		s.opMu.Lock()
		changed := s.setRangeValueAtLocked(hitNode, x)
		rt := s.jsRT
		s.opMu.Unlock()
		if changed {
			if rt != nil {
				rt.DispatchTrustedInput(hitNode, nil, "", false)
			} else {
				event := dom.NewTrustedInputEvent("input", true, false, nil, "", false)
				dom.DispatchEvent(hitNode, &event.Event)
			}
			dom.DispatchEvent(hitNode, dom.NewTrustedEvent("change", true, false))
		}
		if count == 2 {
			dispatchDoubleClick(hitNode, x, y)
		}
		return true
	}

	n := s.activatableAt(x, y)
	if captured != nil {
		n = captured
	}
	if n == nil {
		if clickNode != nil {
			if s.jsRT != nil {
				s.jsRT.SetTransientUserActivation(true)
			}
			click := newPointerClickEvent(x, y, count)
			activated := false
			if dom.DispatchEvent(clickNode, click) {
				activated = s.activateLabeledControl(clickNode, x, y)
			}
			if sel := s.openableSelect(clickNode); sel != nil && sel != dismissedPopup {
				s.openSelectPopup(sel, x, y)
				return true
			}
			if count == 2 {
				dispatchDoubleClick(hitNode, x, y)
			}
			if activated {
				return true
			}
		}
		return dismissed || dismissedPopup != nil
	}
	if s.jsRT != nil {
		s.jsRT.SetTransientUserActivation(true)
	}
	ev := newPointerClickEvent(x, y, count)
	if !dom.DispatchEvent(n, ev) {
		return true
	}
	s.runClickDefault(n)
	if count == 2 {
		dispatchDoubleClick(n, x, y)
	}
	return true
}

type pressSequence struct {
	node  *dom.Node
	at    time.Time
	x     float32
	y     float32
	count int
}

const (
	multiPressInterval = 500 * time.Millisecond
	multiPressSlop     = float32(4)
)

func (s *Session) nextPressCount(target *dom.Node, x, y float32) int {
	return nextCountIn(&s.press, target, x, y)
}

func nextCountIn(seq *pressSequence, target *dom.Node, x, y float32) int {
	now := time.Now()
	repeated := seq.node == target && target != nil &&
		now.Sub(seq.at) <= multiPressInterval &&
		abs32(x-seq.x) <= multiPressSlop && abs32(y-seq.y) <= multiPressSlop
	if repeated {
		seq.count++
	} else {
		seq.count = 1
	}
	seq.node = target
	seq.at = now
	seq.x = x
	seq.y = y
	return seq.count
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func newPointerClickEvent(x, y float32, count int) *dom.Event {
	click := dom.NewTrustedPointerEvent("click", int32(x), int32(y), 0)
	if pointer := click.AsPointer(); pointer != nil {
		pointer.Detail = count
	}
	return click
}

func dispatchDoubleClick(target *dom.Node, x, y float32) {
	if target == nil {
		return
	}
	dom.DispatchEvent(target, dom.NewTrustedMouseEvent("dblclick", int32(x), int32(y), 0, 0, 2))
}

func (s *Session) dispatchPointerSequence(target *dom.Node, x, y float32, disabled bool, count int) *dom.Node {
	if target == nil || s.Doc == nil {
		return nil
	}
	cx, cy := int32(x), int32(y)
	s.keyboardFocusModality = false
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(false)
	}
	s.Doc.BeginPointerPress()
	defer s.Doc.EndPointerPress()
	down := dom.NewTrustedPointerEvent("pointerdown", cx, cy, 0)
	if pointer := down.AsPointer(); pointer != nil {
		pointer.Buttons = 1
	}
	dom.DispatchEvent(target, down)
	if disabled {
		dom.DispatchEvent(target, dom.NewTrustedPointerEvent("pointerup", cx, cy, 0))
		return nil
	}
	mouseDown := dom.NewTrustedMouseEvent("mousedown", cx, cy, 0, 1, count)
	if dom.DispatchEvent(target, mouseDown) {
		if s.FocusControl(x, y) {
			s.opMu.Lock()
			s.pressFocusChanged = true
			s.opMu.Unlock()
		}
	}
	if captured := s.Doc.PromotePointerCapture(); captured != nil {
		dom.DispatchEvent(captured, dom.NewTrustedPointerEvent("gotpointercapture", cx, cy, -1))
	}
	upTarget := target
	activeCapture := s.Doc.CapturedPointerNode()
	if activeCapture != nil {
		upTarget = activeCapture
	}
	dom.DispatchEvent(upTarget, dom.NewTrustedPointerEvent("pointerup", cx, cy, 0))
	dom.DispatchEvent(upTarget, dom.NewTrustedMouseEvent("mouseup", cx, cy, 0, 0, count))
	if lost := s.Doc.TakeLostPointerCapture(); lost != nil {
		dom.DispatchEvent(lost, dom.NewTrustedPointerEvent("lostpointercapture", cx, cy, -1))
	}
	return activeCapture
}

type auxPressSequence struct {
	node     *dom.Node
	button   int
	count    int
	disabled bool
}

func auxButtonBits(button int) int {
	if button == 1 {
		return 4
	}
	return 2
}

func (s *Session) hitElementAt(x, y float32) *dom.Node {
	n := s.nodeAt(x, y)
	for n != nil && !n.Element() {
		n = n.Parent
	}
	return n
}

func commonAncestorNode(a, b *dom.Node) *dom.Node {
	if a == nil || b == nil {
		return nil
	}
	ancestors := make(map[*dom.Node]bool)
	for n := a; n != nil; n = n.Parent {
		ancestors[n] = true
	}
	for n := b; n != nil; n = n.Parent {
		if ancestors[n] {
			return n
		}
	}
	return nil
}

func (s *Session) RightPressAt(x, y float32) bool {
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	if s.Doc == nil {
		return false
	}
	target := s.hitElementAt(x, y)
	if target == nil {
		s.auxPress = nil
		return false
	}
	count := nextCountIn(&s.pressRight, target, x, y)
	return s.dispatchAuxPress(target, x, y, 2, count, disabledFormControlAt(target) != nil)
}

func (s *Session) RightReleaseAt(x, y float32) bool {
	_, completed := s.dispatchAuxRelease(x, y, 2)
	return completed
}

func (s *Session) MiddlePressAt(x, y float32) bool {
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	if s.Doc == nil {
		return false
	}
	target := s.hitElementAt(x, y)
	if target == nil {
		s.auxPress = nil
		return false
	}
	count := nextCountIn(&s.pressMiddle, target, x, y)
	s.dispatchAuxPress(target, x, y, 1, count, disabledFormControlAt(target) != nil)
	return true
}

func (s *Session) MiddleReleaseAt(x, y float32) (auxclickPrevented, completed bool) {
	return s.dispatchAuxRelease(x, y, 1)
}

func (s *Session) dispatchAuxPress(target *dom.Node, x, y float32, button, count int, disabled bool) bool {
	if s.auxPress != nil {
		s.Doc.EndPointerPress()
		s.auxPress = nil
	}
	cx, cy := int32(x), int32(y)
	s.keyboardFocusModality = false
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(false)
	}
	bits := auxButtonBits(button)
	s.Doc.BeginPointerPress()
	down := dom.NewTrustedPointerEvent("pointerdown", cx, cy, button)
	if pointer := down.AsPointer(); pointer != nil {
		pointer.Buttons = bits
	}
	dom.DispatchEvent(target, down)
	if !disabled {
		mouseDown := dom.NewTrustedMouseEvent("mousedown", cx, cy, button, bits, count)
		if dom.DispatchEvent(target, mouseDown) {
			if s.FocusControl(x, y) {
				s.opMu.Lock()
				s.pressFocusChanged = true
				s.opMu.Unlock()
			}
		}
		if captured := s.Doc.PromotePointerCapture(); captured != nil {
			dom.DispatchEvent(captured, dom.NewTrustedPointerEvent("gotpointercapture", cx, cy, -1))
		}
	}
	s.auxPress = &auxPressSequence{node: target, button: button, count: count, disabled: disabled}
	if button != 2 {
		return false
	}
	menu := dom.NewTrustedPointerEvent("contextmenu", cx, cy, button)
	if pointer := menu.AsPointer(); pointer != nil {
		pointer.Buttons = bits
	}
	return !dom.DispatchEvent(target, menu)
}

func (s *Session) dispatchAuxRelease(x, y float32, button int) (auxclickPrevented, completed bool) {
	pending := s.auxPress
	if pending == nil || pending.button != button || s.Doc == nil {
		return false, false
	}
	s.auxPress = nil
	cx, cy := int32(x), int32(y)
	upTarget := pending.node
	auxTarget := pending.node
	if captured := s.Doc.CapturedPointerNode(); captured != nil {
		upTarget = captured
		auxTarget = captured
	} else if releaseTarget := s.hitElementAt(x, y); releaseTarget != nil {
		upTarget = releaseTarget
		if ancestor := commonAncestorNode(pending.node, releaseTarget); ancestor != nil {
			auxTarget = ancestor
		}
	}
	dom.DispatchEvent(upTarget, dom.NewTrustedPointerEvent("pointerup", cx, cy, button))
	if !pending.disabled {
		dom.DispatchEvent(upTarget, dom.NewTrustedMouseEvent("mouseup", cx, cy, button, 0, pending.count))
	}
	lost := s.Doc.TakeLostPointerCapture()
	s.Doc.EndPointerPress()
	if lost != nil {
		dom.DispatchEvent(lost, dom.NewTrustedPointerEvent("lostpointercapture", cx, cy, -1))
	}
	aux := dom.NewTrustedPointerEvent("auxclick", cx, cy, button)
	if pointer := aux.AsPointer(); pointer != nil {
		pointer.Detail = pending.count
	}
	return !dom.DispatchEvent(auxTarget, aux), true
}

func (s *Session) toggleDetailsWithoutRuntime(n *dom.Node) {
	wasOpen := n.HasAttribute("open")
	if wasOpen {
		n.RemoveAttribute("open")
	} else {
		n.SetAttribute("open", "")
	}
	oldState, newState := "closed", "open"
	if wasOpen {
		oldState, newState = "open", "closed"
	}
	event := dom.NewTrustedToggleEvent("toggle", false, false, oldState, newState)
	dom.DispatchEvent(n, &event.Event)
	if wasOpen {
		return
	}
	for _, peer := range dom.CloseOtherNamedDetails(n) {
		peerEvent := dom.NewTrustedToggleEvent("toggle", false, false, "open", "closed")
		dom.DispatchEvent(peer, &peerEvent.Event)
	}
}

func (s *Session) runClickDefault(n *dom.Node) {
	typ := strings.ToLower(n.GetAttribute("type"))
	switch n.Data {
	case "input":
		if targetID := n.GetAttribute("popovertarget"); targetID != "" {
			action := strings.ToLower(n.GetAttribute("popovertargetaction"))
			s.handlePopoverTarget(targetID, action)
			return
		}
		switch typ {
		case "checkbox", "radio":
			s.ToggleControl(n)
		case "file":
			if !dom.IsFormControlDisabled(n) {
				s.queueFilePicker(n)
			}
		case "submit":
			if form := FindForm(n); form != nil {
				s.SubmitForm(form, n)
			}
		case "reset":
			if form := FindForm(n); form != nil {
				s.ResetForm(form)
			}
		}
	case "summary":
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Element() && p.Data == "details" {
				if s.jsRT != nil {
					s.jsRT.SetDetailsOpen(p, !p.HasAttribute("open"), nil)
				} else {
					s.toggleDetailsWithoutRuntime(p)
				}
				break
			}
		}
	case "details":
		hasSummary := false
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "summary" {
				hasSummary = true
				break
			}
		}
		if !hasSummary {
			if s.jsRT != nil {
				s.jsRT.SetDetailsOpen(n, !n.HasAttribute("open"), nil)
			} else {
				s.toggleDetailsWithoutRuntime(n)
			}
		}
	case "button":
		if targetID := n.GetAttribute("commandfor"); targetID != "" {
			action := strings.ToLower(strings.TrimSpace(n.GetAttribute("command")))
			if action == "toggle" && s.Doc != nil {
				if target := s.Doc.ElementByID(targetID); target != nil && target.Data == "details" {
					if s.jsRT != nil {
						s.jsRT.SetDetailsOpen(target, !target.HasAttribute("open"), n)
					} else {
						wasOpen := target.HasAttribute("open")
						if wasOpen {
							target.RemoveAttribute("open")
						} else {
							target.SetAttribute("open", "")
						}
						oldState, newState := "closed", "open"
						if wasOpen {
							oldState, newState = "open", "closed"
						}
						event := dom.NewTrustedToggleEvent("toggle", false, false, oldState, newState)
						event.Source = n
						dom.DispatchEvent(target, &event.Event)
					}
					return
				}
			}
			switch action {
			case "show-popover":
				s.handlePopoverTarget(targetID, "show")
				return
			case "hide-popover":
				s.handlePopoverTarget(targetID, "hide")
				return
			case "toggle-popover":
				s.handlePopoverTarget(targetID, "toggle")
				return
			}
		}
		if targetID := n.GetAttribute("popovertarget"); targetID != "" {
			action := strings.ToLower(n.GetAttribute("popovertargetaction"))
			s.handlePopoverTarget(targetID, action)
			return
		}
		btnType := strings.ToLower(n.GetAttribute("type"))
		switch btnType {
		case "submit", "":
			if form := FindForm(n); form != nil {
				s.SubmitForm(form, n)
			}
		case "reset":
			if form := FindForm(n); form != nil {
				s.ResetForm(form)
			}
		}
	}
}

func (s *Session) activatableAt(x, y float32) *dom.Node {
	if s.Arena == nil {
		return nil
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		if !hitBoxContains(obj, x, y) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if IsActivatable(cur.Node) {
				return cur.Node
			}
		}
	}
	return nil
}
