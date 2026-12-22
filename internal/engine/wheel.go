package engine

import "github.com/vyquocvu/goosie/internal/dom"

func (s *Session) WheelAction(x, y float32, deltaX, deltaY float64) {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return
	}
	s.refreshLayoutForCSSOMRead()
	target := s.gestureTargetAt(x, y)
	if rt.DispatchTrustedWheel(target, x, y, deltaX, deltaY) {
		rt.ScrollChainBy(target, deltaX, deltaY)
	}
}

func (s *Session) HandleWheel(x, y float32, deltaX, deltaY float64) (remX, remY float64, innerScrolled, prevented bool) {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return deltaX, deltaY, false, false
	}
	target := s.gestureTargetAt(x, y)
	if target == nil {
		return deltaX, deltaY, false, false
	}
	if hasWheel, _ := rt.WheelListenerState(target); hasWheel {
		if !rt.DispatchTrustedWheel(target, x, y, deltaX, deltaY) {
			return 0, 0, false, true
		}
	}
	remX, remY, innerScrolled = rt.ConsumeElementScrollChain(target, deltaX, deltaY)
	return remX, remY, innerScrolled, false
}

func (s *Session) TestDriverWheelAction(x, y float32, deltaX, deltaY float64) {
	s.WheelAction(x, y, deltaX, deltaY)
}

func (s *Session) gestureTargetAt(x, y float32) *dom.Node {
	target := s.gestureNodeAt(x, y)
	for target != nil && !target.Element() {
		target = target.Parent
	}
	if target != nil {
		return target
	}
	if s.Doc == nil {
		return nil
	}
	if s.Doc.Body != nil {
		return s.Doc.Body
	}
	return s.Doc.HTML
}
