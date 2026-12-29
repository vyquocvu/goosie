package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) FocusNext() {
	s.FocusFrom(nil, false)
}

func (s *Session) FocusFrom(from *dom.Node, backwards bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil {
		return
	}
	if s.advanceSegmentedFocusLocked(backwards) {
		return
	}
	controls := tabbableControls(s.Doc)
	if len(controls) == 0 {
		return
	}
	idx := -1
	if from != nil && from.IsConnected() {
		positions := focusTreePositions(s.Doc)
		if at, ok := positions[from]; ok {
			if backwards {
				idx = 0
				for i, control := range controls {
					if position, found := positions[control]; found && position >= at {
						idx = i
						break
					}
				}
			} else {
				idx = len(controls) - 1
				for i, control := range controls {
					if position, found := positions[control]; found && position > at {
						idx = i - 1
						break
					}
				}
			}
		}
	}
	if idx < 0 {
		for i, c := range controls {
			if c == s.focus {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		if groupIndex := radioTabGroupIndex(s.focus, controls); groupIndex >= 0 {
			idx = groupIndex - 1
		}
	}
	if idx < 0 && from == nil {
		anchor := s.focusTabAfter
		if backwards {
			anchor = s.focusTabBefore
		}
		if anchor != nil && anchor.IsConnected() {
			for i, c := range controls {
				if c == anchor {
					if backwards {
						idx = i + 1
					} else {
						idx = i - 1
					}
					break
				}
			}
		}
	}
	s.focusTabAfter = nil
	s.focusTabBefore = nil
	step := 1
	if backwards {
		step = -1
	}
	next := controls[(idx+step+len(controls))%len(controls)]
	s.clearKeyboardActiveLocked()
	if s.focus != nil {
		s.noteControlBlur(s.focus)
		s.segmentedFocus = nil
		css.SetFocus(s.focus, false)
		css.SetFocusVisible(s.focus, false)
		dom.DispatchEvent(s.focus, dom.NewTrustedEvent("blur", false, false))
		dom.DispatchEvent(s.focus, dom.NewTrustedEvent("focusout", true, false))
		if s.focusUserChanged && s.controlValue(s.focus) != s.focusValue {
			dom.DispatchEvent(s.focus, dom.NewTrustedEvent("change", true, true))
		}
	}
	s.focus = next
	s.focusState.Store(next)
	s.marked = ""
	s.controlSelectionActive = false
	s.caret = len([]rune(s.controlValue(next)))
	s.controlSelectionAnchor = s.caret
	s.syncControlSelectionLocked()
	s.focusValue = s.controlValue(next)
	s.focusUserChanged = false
	s.segmentedFocus = newSegmentedInputState(next, segmentedInputType(next))
	css.SetFocus(next, true)
	css.SetFocusVisible(next, true)
	dom.DispatchEvent(next, dom.NewTrustedEvent("focus", false, false))
	dom.DispatchEvent(next, dom.NewTrustedEvent("focusin", true, false))
	s.scrollFocusedNodeIntoViewLocked(next)
}

func focusTreePositions(doc *dom.Document) map[*dom.Node]int {
	positions := make(map[*dom.Node]int)
	index := 0
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		positions[node] = index
		index++
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
	}
	if doc != nil {
		walk(&doc.Node)
	}
	return positions
}

func (s *Session) FocusPrev() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil {
		return
	}
	if s.advanceSegmentedFocusLocked(true) {
		return
	}
	controls := tabbableControls(s.Doc)
	if len(controls) == 0 {
		return
	}
	idx := 0
	for i, c := range controls {
		if c == s.focus {
			idx = i
			break
		}
	}
	if idx == 0 && controls[0] != s.focus {
		if groupIndex := radioTabGroupIndex(s.focus, controls); groupIndex >= 0 {
			idx = groupIndex + 1
		}
	}
	if idx == 0 && controls[0] != s.focus && s.focusTabBefore != nil && s.focusTabBefore.IsConnected() {
		for i, c := range controls {
			if c == s.focusTabBefore {
				idx = i + 1
				break
			}
		}
	}
	s.focusTabAfter = nil
	s.focusTabBefore = nil
	prev := controls[(idx-1+len(controls))%len(controls)]
	s.clearKeyboardActiveLocked()
	if s.focus != nil {
		s.noteControlBlur(s.focus)
		s.segmentedFocus = nil
		css.SetFocus(s.focus, false)
		css.SetFocusVisible(s.focus, false)
		dom.DispatchEvent(s.focus, dom.NewTrustedEvent("blur", false, false))
		dom.DispatchEvent(s.focus, dom.NewTrustedEvent("focusout", true, false))
		if s.focusUserChanged && s.controlValue(s.focus) != s.focusValue {
			dom.DispatchEvent(s.focus, dom.NewTrustedEvent("change", true, true))
		}
	}
	s.focus = prev
	s.focusState.Store(prev)
	s.marked = ""
	s.controlSelectionActive = false
	s.caret = len([]rune(s.controlValue(prev)))
	s.controlSelectionAnchor = s.caret
	s.syncControlSelectionLocked()
	s.focusValue = s.controlValue(prev)
	s.focusUserChanged = false
	s.segmentedFocus = newSegmentedInputState(prev, segmentedInputType(prev))
	css.SetFocus(prev, true)
	css.SetFocusVisible(prev, true)
	dom.DispatchEvent(prev, dom.NewTrustedEvent("focus", false, false))
	dom.DispatchEvent(prev, dom.NewTrustedEvent("focusin", true, false))
	s.scrollFocusedNodeIntoViewLocked(prev)
}

func (s *Session) scrollFocusedNodeIntoViewLocked(n *dom.Node) {
	if s == nil || s.jsRT == nil || s.viewportH <= 0 {
		return
	}
	obj := s.objectFor(n)
	if obj == nil {
		return
	}
	_, top, _, bottom := obj.BorderRect()
	if obj.Style != nil && obj.Style.Position == style.PositionSticky {
		top = obj.StaticY
		if parent := s.Arena.Get(obj.Parent); parent != nil {
			_, py, _, _ := parent.ContentRect()
			top -= py
		}
		bottom = top + obj.BorderH()
	}
	scrollY := float32(s.jsRT.WindowScrollY())
	if top < scrollY {
		scrollY = top
	} else if bottom > scrollY+s.viewportH {
		scrollY = bottom - s.viewportH
	}
	if scrollY < 0 {
		scrollY = 0
	}
	s.jsRT.SetWindowScrollY(float64(scrollY))
}

func TabbableControls(doc *dom.Document) []*dom.Node {
	if doc == nil {
		return nil
	}
	var candidates []*dom.Node
	walkForTabbable(&doc.Node, &candidates)
	if modal := topmostModalDialog(doc); modal != nil {
		withinModal := candidates[:0]
		for _, node := range candidates {
			if nodeWithin(node, modal) {
				withinModal = append(withinModal, node)
			}
		}
		candidates = withinModal
	}
	groups := make(map[radioTabGroupKey][]*dom.Node)
	for _, node := range candidates {
		if !isRadioInput(node) {
			continue
		}
		name := node.GetAttribute("name")
		if name == "" {
			continue
		}
		key := radioTabGroupKey{owner: radioTabFormOwner(node), name: name}
		groups[key] = append(groups[key], node)
	}
	selected := make(map[radioTabGroupKey]*dom.Node, len(groups))
	for key, members := range groups {
		var firstEnabled, checked *dom.Node
		for _, member := range members {
			if !isTabbable(member) {
				continue
			}
			if firstEnabled == nil {
				firstEnabled = member
			}
			if checkedRadio(member) {
				checked = member
				break
			}
		}
		if checked != nil {
			selected[key] = checked
		} else if firstEnabled != nil {
			selected[key] = firstEnabled
		}
	}
	result := make([]*dom.Node, 0, len(candidates))
	for _, node := range candidates {
		if !isRadioInput(node) || node.GetAttribute("name") == "" {
			result = append(result, node)
			continue
		}
		key := radioTabGroupKey{owner: radioTabFormOwner(node), name: node.GetAttribute("name")}
		if selected[key] == node {
			result = append(result, node)
		}
	}
	return result
}

type radioTabGroupKey struct {
	owner *dom.Node
	name  string
}

func isRadioInput(n *dom.Node) bool {
	return n != nil && n.Element() && n.Data == "input" && strings.EqualFold(n.GetAttribute("type"), "radio")
}

func checkedRadio(n *dom.Node) bool {
	return IsChecked(n)
}

func radioTabFormOwner(n *dom.Node) *dom.Node {
	if n.FormOwner != nil {
		return n.FormOwner
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Element() && parent.Data == "form" {
			return parent
		}
	}
	return nil
}

func radioTabGroupIndex(n *dom.Node, controls []*dom.Node) int {
	if !isRadioInput(n) || n.GetAttribute("name") == "" {
		return -1
	}
	key := radioTabGroupKey{owner: radioTabFormOwner(n), name: n.GetAttribute("name")}
	for i, candidate := range controls {
		if !isRadioInput(candidate) || candidate.GetAttribute("name") == "" {
			continue
		}
		if (radioTabGroupKey{owner: radioTabFormOwner(candidate), name: candidate.GetAttribute("name")}) == key {
			return i
		}
	}
	return -1
}

func tabbableControls(doc *dom.Document) []*dom.Node {
	return TabbableControls(doc)
}

func walkForTabbable(n *dom.Node, result *[]*dom.Node) {
	if n.Element() && isTabbable(n) {
		*result = append(*result, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkForTabbable(c, result)
	}
}

func isTabbable(n *dom.Node) bool {
	if !n.Element() {
		return false
	}
	if dom.IsFormControlDisabled(n) {
		return false
	}
	for ancestor := n; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.HasAttribute("inert") {
			return false
		}
	}
	if n.HasAttribute("tabindex") {
		tabIndex, err := strconv.Atoi(strings.TrimSpace(n.GetAttribute("tabindex")))
		return err == nil && tabIndex >= 0
	}
	if n.CustomSubmitBehavior {
		return true
	}
	switch n.Data {
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		return typ != "hidden"
	case "textarea", "select", "button":
		return true
	case "a":
		return n.HasAttribute("href")
	}
	return dom.IsContentEditable(n)
}

func topmostModalDialog(doc *dom.Document) *dom.Node {
	if doc == nil {
		return nil
	}
	var topmost *dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && node.Data == "dialog" && node.IsModal && node.HasAttribute("open") {
			topmost = node
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
	}
	walk(&doc.Node)
	return topmost
}

func nodeWithin(node, ancestor *dom.Node) bool {
	if node == nil || ancestor == nil {
		return false
	}
	for current := node; current != nil; current = current.Parent {
		if current == ancestor {
			return true
		}
	}
	return false
}
