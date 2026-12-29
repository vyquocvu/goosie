package engine

import (
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (s *Session) SetHover(x, y float32) bool {
	s.opMu.Lock()
	if s.Arena == nil {
		s.opMu.Unlock()
		return false
	}
	target := s.hoverTargetAt(x, y)
	prev := s.hovered
	if target == prev {
		s.opMu.Unlock()
		if target != nil {
			dispatchHoverEvents(target, nil, nil, x, y)
		}
		return false
	}
	leave, enter := hoverBoundaryChains(prev, target)
	s.hovered = target
	if boundary := topLayerBoundary(target); boundary != nil {
		for n := boundary.Parent; n != nil; n = n.Parent {
			if n.Element() && css.IsHovered(n) {
				css.SetHover(n, false)
			}
		}
	}
	for _, n := range leave {
		if n.Element() {
			css.SetHover(n, false)
		}
	}
	for _, n := range enter {
		if n.Element() {
			css.SetHover(n, true)
		}
	}
	s.opMu.Unlock()
	dispatchHoverEvents(target, leave, enter, x, y)
	return true
}

func (s *Session) hoverTargetAt(x, y float32) *dom.Node {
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
		if obj.Node != nil && obj.Node.Element() {
			return obj.Node
		}
	}
	return nil
}

func topLayerBoundary(n *dom.Node) *dom.Node {
	for current := n; current != nil; current = current.Parent {
		if current.IsTopLayerElement() {
			return current
		}
	}
	return nil
}

func hoverBoundaryChains(prev, next *dom.Node) (leave, enter []*dom.Node) {
	if prev != nil {
		inNext := make(map[*dom.Node]bool)
		for c := next; c != nil; c = c.Parent {
			inNext[c] = true
		}
		boundary := topLayerBoundary(prev)
		for c := prev; c != nil && !inNext[c]; c = c.Parent {
			leave = append(leave, c)
			if c == boundary {
				break
			}
		}
	}
	if next != nil {
		inPrev := make(map[*dom.Node]bool)
		for c := prev; c != nil; c = c.Parent {
			inPrev[c] = true
		}
		boundary := topLayerBoundary(next)
		for c := next; c != nil && !inPrev[c]; c = c.Parent {
			enter = append(enter, c)
			if c == boundary {
				break
			}
		}
		for i, j := 0, len(enter)-1; i < j; i, j = i+1, j-1 {
			enter[i], enter[j] = enter[j], enter[i]
		}
	}
	return leave, enter
}

func dispatchHoverEvents(target *dom.Node, leave, enter []*dom.Node, x, y float32) {
	px, py := int32(x), int32(y)
	if len(leave) > 0 {
		dom.DispatchEvent(leave[0], dom.NewTrustedPointerEvent("pointerout", px, py, -1))
		for _, n := range leave {
			dom.DispatchEvent(n, dom.NewTrustedPointerEventFlags("pointerleave", px, py, -1, false, false))
		}
	}
	if len(enter) > 0 {
		dom.DispatchEvent(target, dom.NewTrustedPointerEvent("pointerover", px, py, -1))
		for _, n := range enter {
			dom.DispatchEvent(n, dom.NewTrustedPointerEventFlags("pointerenter", px, py, -1, false, false))
		}
	}
	if len(leave) > 0 {
		dom.DispatchEvent(leave[0], dom.NewTrustedMouseEvent("mouseout", px, py, 0, 0, 0))
		for _, n := range leave {
			dom.DispatchEvent(n, dom.NewTrustedMouseEventFlags("mouseleave", px, py, 0, 0, 0, false, false))
		}
	}
	if len(enter) > 0 {
		dom.DispatchEvent(target, dom.NewTrustedMouseEvent("mouseover", px, py, 0, 0, 0))
		for _, n := range enter {
			dom.DispatchEvent(n, dom.NewTrustedMouseEventFlags("mouseenter", px, py, 0, 0, 0, false, false))
		}
	}
	if target != nil {
		dom.DispatchEvent(target, dom.NewTrustedPointerEvent("pointermove", px, py, -1))
		dom.DispatchEvent(target, dom.NewTrustedMouseEvent("mousemove", px, py, 0, 0, 0))
	}
}

func (s *Session) SetActiveAt(x, y float32, pressed bool) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	var active *dom.Node
	if pressed && s.Arena != nil {
		objs := s.Arena.Objects
		for i := len(objs) - 1; i >= 1; i-- {
			obj := &objs[i]
			if obj.Style != nil && obj.Style.PointerEvents == "none" {
				continue
			}
			x0, y0, x1, y1 := obj.BorderRect()
			if x < x0 || x >= x1 || y < y0 || y >= y1 || obj.Node == nil || !obj.Node.Element() {
				continue
			}
			if dom.IsFormControlDisabled(obj.Node) {
				break
			}
			active = obj.Node
			break
		}
	}
	if active == s.active {
		return false
	}
	for n := s.active; n != nil && n.Element(); n = n.Parent {
		css.SetActive(n, false)
	}
	s.active = active
	boundary := topLayerBoundary(active)
	for n := active; n != nil && n.Element(); n = n.Parent {
		css.SetActive(n, true)
		if n == boundary {
			break
		}
	}
	return true
}
