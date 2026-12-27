package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (s *Session) FireScrollEvent() {
	if s.Doc == nil {
		return
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.QueueViewportScroll()
		return
	}
	ev := dom.NewTrustedEvent("scroll", true, false)
	dom.DispatchEvent(&s.Doc.Node, ev)
}

func (s *Session) SetViewportSize(width, height float32) {
	if s == nil {
		return
	}
	s.opMu.Lock()
	if finite(float64(width)) && width > 0 && width <= MaxGeometry {
		s.viewportW = width
	}
	if finite(float64(height)) && height > 0 && height <= MaxGeometry {
		s.viewportH = height
	}
	rt := s.jsRT
	viewportW, viewportH := s.viewportW, s.viewportH
	s.opMu.Unlock()
	if rt != nil {
		rt.SetViewportRect(0, 0, viewportW, viewportH)
	}
}

func (s *Session) SetPointerCapabilities(canHover, finePointer bool) {
	if s == nil {
		return
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.SetPointerCapabilities(canHover, finePointer)
	}
}

func (s *Session) FireResizeEvent() {
	if s == nil || s.Doc == nil {
		return
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.DispatchWindowResize()
		return
	}
	ev := dom.NewTrustedEvent("resize", false, false)
	dom.DispatchEvent(&s.Doc.Node, ev)
}

type heldKey struct {
	key       string
	node      *dom.Node
	prevented bool
}

func (s *Session) KeyDown(key string, shift, ctrl, alt, meta bool) bool {
	if s.Doc == nil {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	code, location := dom.KeyboardEventCode(key)
	if s.dispatchKeyDown(key, code, location, shift, ctrl, alt, meta, false) {
		return false
	}
	if s.pendingKey != nil {
		return false
	}
	if s.keyPressCancelledLocked(key, shift, ctrl, alt, meta) {
		return false
	}
	if s.accessKeyAction(key, shift, ctrl, alt, meta) {
		return true
	}
	return s.keyDefaultAction(key, shift)
}

func (s *Session) dispatchKeyDown(key, code string, location int, shift, ctrl, alt, meta, composing bool) bool {
	s.keyboardFocusModality = true
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(true)
	}
	s.pendingKey = nil
	s.clearKeyboardActiveLocked()
	active := s.keyboardActivationTarget(key)
	if active != nil {
		s.keyboardActive = active
		s.keyboardActiveMarked = markKeyboardActive(active)
	}

	identity := code
	if identity == "" {
		identity = key
	}
	if s.keysDown == nil {
		s.keysDown = make(map[string]bool)
	}
	repeat := s.keysDown[identity]
	s.keysDown[identity] = true
	s.lastKeyDownIdentity = identity
	s.lastKeyDownRepeat = repeat

	down := dom.NewKeyboardEvent("keydown", true, true, key, code)
	down.ShiftKey, down.CtrlKey, down.AltKey, down.MetaKey = shift, ctrl, alt, meta
	down.Repeat = repeat
	down.Location = location
	down.IsComposing = composing
	prevented := !dom.DispatchEvent(s.keyTarget(), &down.Event)
	if active != nil {
		s.pendingKey = &heldKey{key: key, node: active, prevented: prevented}
	}
	if prevented {
		s.clearKeyboardActiveLocked()
	}
	return prevented
}

func (s *Session) KeyDownCancelled(key string, shift, ctrl, alt, meta bool) bool {
	if s.Doc == nil {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	code, location := dom.KeyboardEventCode(key)
	return s.dispatchKeyDown(key, code, location, shift, ctrl, alt, meta, false)
}

func (s *Session) KeyDownCancelledWithCode(key, code string, shift, ctrl, alt, meta bool) bool {
	if s.Doc == nil {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	_, location := dom.KeyboardEventCode(code)
	return s.dispatchKeyDown(key, code, location, shift, ctrl, alt, meta, false)
}

func (s *Session) KeyPressCancelled(key string, shift, ctrl, alt, meta bool) bool {
	if s == nil || s.Doc == nil {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	return s.keyPressCancelledLocked(key, shift, ctrl, alt, meta)
}

func (s *Session) keyPressCancelledLocked(key string, shift, ctrl, alt, meta bool) bool {
	if s == nil || s.Doc == nil || ctrl || meta {
		return false
	}
	if s.Composing() {
		return false
	}
	host := s.focus
	if host == nil || !(dom.IsContentEditable(host) || textSelectableControl(host)) {
		return false
	}
	charCode := 0
	if key == "Enter" {
		charCode = 13
	} else {
		runes := []rune(key)
		if len(runes) != 1 || runes[0] < 0x20 || runes[0] == 0x7f {
			return false
		}
		charCode = int(runes[0])
	}
	code, location := dom.KeyboardEventCode(key)
	identity := code
	if identity == "" {
		identity = key
	}
	press := dom.NewKeyboardEvent("keypress", true, true, key, code)
	press.ShiftKey, press.CtrlKey, press.AltKey, press.MetaKey = shift, ctrl, alt, meta
	press.Repeat = s.lastKeyDownIdentity == identity && s.lastKeyDownRepeat
	press.Location = location
	press.CharCode = charCode
	return !dom.DispatchEvent(s.keyTarget(), &press.Event)
}

func (s *Session) DispatchComposingKeyDown(code string) {
	if s == nil || s.Doc == nil {
		return
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	_, location := dom.KeyboardEventCode(code)
	s.dispatchKeyDown("Process", code, location, false, false, false, false, true)
}

func (s *Session) Composing() bool {
	if s == nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.imeComposing
}

func (s *Session) HasKeyDown(key string) bool {
	if s == nil {
		return false
	}
	code, _ := dom.KeyboardEventCode(key)
	identity := code
	if identity == "" {
		identity = key
	}
	return s.keysDown[identity]
}

func (s *Session) KeyUp(key string, shift, ctrl, alt, meta bool) bool {
	code, _ := dom.KeyboardEventCode(key)
	return s.keyUpWithCode(key, code, shift, ctrl, alt, meta)
}

func (s *Session) KeyUpWithCode(key, code string, shift, ctrl, alt, meta bool) bool {
	return s.keyUpWithCode(key, code, shift, ctrl, alt, meta)
}

func (s *Session) keyUpWithCode(key, code string, shift, ctrl, alt, meta bool) bool {
	if s.Doc == nil {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	pending := s.pendingKey
	s.pendingKey = nil

	_, location := dom.KeyboardEventCode(code)
	identity := code
	if identity == "" {
		identity = key
	}
	delete(s.keysDown, identity)

	up := dom.NewKeyboardEvent("keyup", true, true, key, code)
	up.ShiftKey, up.CtrlKey, up.AltKey, up.MetaKey = shift, ctrl, alt, meta
	up.Location = location
	dom.DispatchEvent(s.keyTarget(), &up.Event)

	activated := pending != nil && pending.key == key && !pending.prevented &&
		pending.node == s.focus && s.activateKeyboardTarget(pending.node)
	s.clearKeyboardActiveLocked()
	return activated
}

func (s *Session) HasHeldKey(key string) bool {
	return s != nil && s.pendingKey != nil && s.pendingKey.key == key
}

func (s *Session) HeldKeyPrevented(key string) bool {
	return s != nil && s.pendingKey != nil && s.pendingKey.key == key && s.pendingKey.prevented
}

func (s *Session) PressKey(key string, shift, ctrl, alt, meta bool) bool {
	down := s.KeyDown(key, shift, ctrl, alt, meta)
	up := s.KeyUp(key, shift, ctrl, alt, meta)
	return down || up
}

func (s *Session) accessKeyAction(key string, shift, ctrl, alt, meta bool) bool {
	if s == nil || s.Doc == nil || meta || !alt || !(ctrl || shift) {
		return false
	}
	if len([]rune(key)) != 1 {
		return false
	}
	target := accessKeyTarget(s.Doc, key)
	if target == nil {
		return false
	}
	s.SetKeyboardFocusModality(true)
	s.FocusNode(target)
	if IsActivatable(target) {
		s.activateKeyboardTarget(target)
	}
	return true
}

func accessKeyTarget(doc *dom.Document, key string) *dom.Node {
	var found *dom.Node
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if n == nil || found != nil {
			return
		}
		if n.Element() && accessKeyMatches(n, key) && programmaticallyFocusable(n) {
			found = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
			if found != nil {
				return
			}
		}
		if n.ShadowRoot != nil {
			for child := n.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
				if found != nil {
					return
				}
			}
		}
	}
	walk(&doc.Node)
	return found
}

func accessKeyMatches(n *dom.Node, key string) bool {
	if n == nil || !n.HasAttribute("accesskey") {
		return false
	}
	for _, token := range strings.Fields(n.GetAttribute("accesskey")) {
		if len([]rune(token)) == 1 && strings.EqualFold(token, key) {
			return true
		}
	}
	return false
}

func (s *Session) keyDefaultAction(key string, shift bool) bool {
	if isRangeInput(s.focus) {
		var action EditAction
		switch key {
		case "ArrowLeft", "ArrowDown":
			action = EditLeft
		case "ArrowRight", "ArrowUp":
			action = EditRight
		case "Home":
			action = EditHome
		case "End":
			action = EditEnd
		case "PageUp":
			action = EditPageUp
		case "PageDown":
			action = EditPageDown
		default:
			action = EditRune
		}
		if action != EditRune {
			s.opMu.Lock()
			changed := s.adjustRangeLocked(s.focus, action)
			s.opMu.Unlock()
			return changed
		}
	}
	switch key {
	case "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End":
		return s.scrollKeyDefault(key, shift)
	case "Tab":
		if shift {
			s.FocusPrev()
		} else {
			s.FocusNext()
		}
	case "Enter":
		if n := s.focus; n != nil && IsActivatable(n) {
			return s.activateKeyboardTarget(n)
		}
	case " ":
		if n := s.focus; IsSpaceActivatable(n) {
			return s.activateKeyboardTarget(n)
		}
		if s.focus == nil || (!textSelectableControl(s.focus) && !dom.IsContentEditable(s.focus)) {
			return s.scrollKeyDefault(key, shift)
		}
	case "Escape":
		if s.selectPopupNode() != nil {
			s.CloseSelectPopup()
			return true
		}
		s.Edit(EditEscape, 0x1b)
	}
	return false
}

func (s *Session) KeyDefaultAction(key string, shift bool) bool {
	return s.keyDefaultAction(key, shift)
}

func (s *Session) scrollKeyDefault(key string, shift bool) bool {
	if s == nil {
		return false
	}
	focus := s.focus
	if textSelectableControl(focus) || focus != nil && dom.IsContentEditable(focus) {
		switch key {
		case "ArrowLeft":
			s.EditWithShift(EditLeft, 0, shift)
		case "ArrowRight":
			s.EditWithShift(EditRight, 0, shift)
		case "ArrowUp":
			if focus.DataAtom == dom.AtomInput {
				s.EditWithShift(EditHome, 0, shift)
			} else {
				s.EditWithShift(EditUp, 0, shift)
			}
		case "ArrowDown":
			if focus.DataAtom == dom.AtomInput {
				s.EditWithShift(EditEnd, 0, shift)
			} else {
				s.EditWithShift(EditDown, 0, shift)
			}
		case "Home":
			s.EditWithShift(EditHome, 0, shift)
		case "End":
			s.EditWithShift(EditEnd, 0, shift)
		case "PageUp", "PageDown":
		default:
			return false
		}
		return true
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return false
	}
	return rt.ScrollForKey(focus, key, shift)
}

func (s *Session) keyboardActivationTarget(key string) *dom.Node {
	n := s.focus
	if n == nil || dom.IsFormControlDisabled(n) {
		return nil
	}
	if key == "Enter" && IsActivatable(n) || key == " " && IsSpaceActivatable(n) {
		return n
	}
	return nil
}

func IsSpaceActivatable(n *dom.Node) bool {
	if n == nil || !n.Element() || dom.IsFormControlDisabled(n) {
		return false
	}
	if n.CustomSubmitBehavior {
		return true
	}
	switch n.Data {
	case "button", "summary":
		return true
	case "input":
		switch strings.ToLower(n.GetAttribute("type")) {
		case "button", "submit", "reset", "checkbox", "radio", "image", "file":
			return true
		}
	}
	return false
}

func markKeyboardActive(n *dom.Node) []*dom.Node {
	var marked []*dom.Node
	boundary := topLayerBoundary(n)
	for cur := n; cur != nil && cur.Element(); cur = cur.Parent {
		if !css.IsActive(cur) {
			css.SetActive(cur, true)
			marked = append(marked, cur)
		}
		if cur == boundary {
			break
		}
	}
	return marked
}

func (s *Session) SetKeyboardActive(n *dom.Node, active bool) {
	if s == nil {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if active {
		if n == nil || !n.Element() || s.keyboardActive == n {
			return
		}
		s.clearKeyboardActiveLocked()
		s.keyboardActive = n
		boundary := topLayerBoundary(n)
		for cur := n; cur != nil && cur.Element(); cur = cur.Parent {
			if !css.IsActive(cur) {
				css.SetActive(cur, true)
				s.keyboardActiveMarked = append(s.keyboardActiveMarked, cur)
			}
			if cur == boundary {
				break
			}
		}
		return
	}
	if n != nil && s.keyboardActive != n {
		return
	}
	s.clearKeyboardActiveLocked()
}

func (s *Session) clearKeyboardActiveLocked() {
	for _, node := range s.keyboardActiveMarked {
		css.SetActive(node, false)
	}
	s.keyboardActive = nil
	s.keyboardActiveMarked = nil
}

func (s *Session) activateKeyboardTarget(n *dom.Node) bool {
	if n != nil && n.CustomSubmitBehavior {
		s.opMu.Lock()
		rt := s.jsRT
		s.opMu.Unlock()
		if rt != nil {
			return rt.ActivateSubmitBehavior(n)
		}
		return false
	}
	click := dom.NewTrustedEvent("click", true, true)
	if !dom.DispatchEvent(n, click) {
		return false
	}
	s.runClickDefault(n)
	return true
}

func (s *Session) keyTarget() *dom.Node {
	if s.focus != nil {
		return s.focus
	}
	if s.Doc.Body != nil {
		return s.Doc.Body
	}
	return &s.Doc.Node
}
