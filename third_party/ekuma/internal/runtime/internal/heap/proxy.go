// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

// ProxyState holds the internal slots of a proxy object.
// A detached global proxy has a nil target. A revoked proxy has both slots nil.
type ProxyState struct {
	target  *Object
	handler *Object
}

// NewProxyState returns a ProxyState with the given target and handler.
func NewProxyState(target, handler *Object) *ProxyState {
	return &ProxyState{
		target:  target,
		handler: handler,
	}
}

func (s *ProxyState) Target() *Object          { return s.target }
func (s *ProxyState) Handler() *Object         { return s.handler }
func (s *ProxyState) SetTarget(target *Object) { s.target = target }
func (s *ProxyState) SetHandler(handler *Object) {
	s.handler = handler
}

// Revoke clears the target and handler of s.
func (s *ProxyState) Revoke() {
	s.target = nil
	s.handler = nil
}

// NewProxyObject is [NewExoticObject] for a proxy, whose [[Call]] and [[Construct]] are fn. fn is
// nil for a proxy that is not callable.
func NewProxyObject(s *Shape, state *ProxyState, fn *Function) *Object {
	return (&PropertyObject{
		kind:  KindObject,
		class: ClassProxy,
		flags: objExotic,
		shape: s,
		fn:    fn,
		ext:   state,
	}).init()
}

func (s *ProxyState) IsGlobal() bool {
	return s.handler != nil && s.handler.class == ClassGlobalProxyHandler
}

func (s *ProxyState) AllowsGlobalAccess(group *Object) bool {
	return s.target != nil && s.handler == group
}
