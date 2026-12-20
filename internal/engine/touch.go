package engine

import (
	"sort"

	"github.com/vyquocvu/goosie/internal/dom"
)

type touchGesture struct {
	target    *dom.Node
	lastX     float32
	lastY     float32
	velX      float64
	velY      float64
	cancelled bool
}

func (s *Session) TestDriverTouchAction(id, phase string, x, y float32) {
	s.opMu.Lock()
	rt := s.jsRT
	if rt == nil {
		s.opMu.Unlock()
		return
	}
	if s.touches == nil {
		s.touches = map[string]*dom.Touch{}
	}
	if s.touchGestures == nil {
		s.touchGestures = map[string]*touchGesture{}
	}
	target := s.gestureTargetAt(x, y)
	touch := s.touches[id]
	gesture := s.touchGestures[id]
	switch phase {
	case "down":
		isNew := gesture == nil
		if touch != nil {
			touch.Target = target
			touch.ClientX, touch.ClientY = float64(x), float64(y)
		} else {
			s.touchSeq++
			touch = &dom.Touch{Identifier: s.touchSeq, ClientX: float64(x), ClientY: float64(y), Target: target}
			s.touches[id] = touch
		}
		if gesture == nil {
			gesture = &touchGesture{target: target, lastX: x, lastY: y}
			s.touchGestures[id] = gesture
		} else {
			gesture.target = target
			gesture.lastX, gesture.lastY = x, y
			gesture.velX, gesture.velY = 0, 0
			gesture.cancelled = false
		}
		start := dom.NewTrustedTouchEvent("touchstart", target, s.heldTouchesLocked(), []*dom.Touch{touch})
		s.opMu.Unlock()
		if isNew {
			rt.BeginTouchScroll()
		}
		if !rt.DispatchTrustedTouch(target, start) {
			s.opMu.Lock()
			gesture.cancelled = true
			gesture.velX, gesture.velY = 0, 0
			s.opMu.Unlock()
		}
	case "move":
		if touch == nil {
			s.opMu.Unlock()
			return
		}
		touch.Target = target
		touch.ClientX, touch.ClientY = float64(x), float64(y)
		var deltaX, deltaY float64
		if gesture != nil {
			deltaX = float64(x - gesture.lastX)
			deltaY = float64(y - gesture.lastY)
			gesture.lastX, gesture.lastY = x, y
			gesture.velX, gesture.velY = -deltaX, -deltaY
		}
		cancelled := gesture != nil && gesture.cancelled
		moveEvent := dom.NewTrustedTouchEvent("touchmove", target, s.heldTouchesLocked(), []*dom.Touch{touch})
		s.opMu.Unlock()
		if !rt.DispatchTrustedTouch(target, moveEvent) {
			s.opMu.Lock()
			if gesture != nil {
				gesture.velX, gesture.velY = 0, 0
			}
			s.opMu.Unlock()
			return
		}
		if cancelled {
			return
		}
		origin := target
		if gesture != nil && gesture.target != nil {
			origin = gesture.target
		}
		rt.ScrollChainByTouch(origin, -deltaX, -deltaY)
	case "up":
		if touch == nil {
			s.opMu.Unlock()
			return
		}
		touch.ClientX, touch.ClientY = float64(x), float64(y)
		delete(s.touches, id)
		delete(s.touchGestures, id)
		var velX, velY float64
		var origin *dom.Node
		cancelled := false
		if gesture != nil {
			velX, velY = gesture.velX, gesture.velY
			if x != gesture.lastX || y != gesture.lastY {
				velX = -float64(x - gesture.lastX)
				velY = -float64(y - gesture.lastY)
			}
			origin = gesture.target
			cancelled = gesture.cancelled
		}
		if origin == nil {
			origin = target
		}
		end := dom.NewTrustedTouchEvent("touchend", target, s.heldTouchesLocked(), []*dom.Touch{touch})
		s.opMu.Unlock()
		rt.DispatchTrustedTouch(target, end)
		if cancelled {
			velX, velY = 0, 0
		}
		rt.EndTouchScroll(origin, velX, velY)
	case "cancel":
		if touch == nil {
			s.opMu.Unlock()
			return
		}
		delete(s.touches, id)
		delete(s.touchGestures, id)
		origin := target
		if gesture != nil && gesture.target != nil {
			origin = gesture.target
		}
		cancel := dom.NewTrustedTouchEvent("touchcancel", target, s.heldTouchesLocked(), []*dom.Touch{touch})
		s.opMu.Unlock()
		rt.DispatchTrustedTouch(target, cancel)
		rt.EndTouchScroll(origin, 0, 0)
	default:
		s.opMu.Unlock()
	}
}

func (s *Session) heldTouchesLocked() []*dom.Touch {
	if len(s.touches) == 0 {
		return nil
	}
	held := make([]*dom.Touch, 0, len(s.touches))
	for _, touch := range s.touches {
		held = append(held, touch)
	}
	sort.Slice(held, func(i, j int) bool { return held[i].Identifier < held[j].Identifier })
	return held
}
