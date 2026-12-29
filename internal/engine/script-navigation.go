package engine

import (
	"sync"

	"github.com/vyquocvu/goosie/internal/js"
)

const maxPendingNavigations = 64

const maxPendingNavigationStateBytes = js.MaxHistoryStateBytes

type navigationState struct {
	mu           sync.Mutex
	pending      []js.NavigationRequest
	pendingBytes int
	closed       bool
}

func (s *Session) queueScriptNavigation(request js.NavigationRequest) {
	s.navigation.mu.Lock()
	defer s.navigation.mu.Unlock()
	if s.navigation.closed || len(s.navigation.pending) >= maxPendingNavigations {
		return
	}
	stateLen := len(request.State)
	if s.navigation.pendingBytes+stateLen > maxPendingNavigationStateBytes {
		return
	}
	request.State = append([]byte(nil), request.State...)
	s.navigation.pending = append(s.navigation.pending, request)
	s.navigation.pendingBytes += stateLen
}

func (s *Session) PopNavigation() (js.NavigationRequest, bool) {
	s.navigation.mu.Lock()
	defer s.navigation.mu.Unlock()
	if s.navigation.closed || len(s.navigation.pending) == 0 {
		return js.NavigationRequest{}, false
	}
	request := s.navigation.pending[0]
	s.navigation.pending[0] = js.NavigationRequest{}
	s.navigation.pending = s.navigation.pending[1:]
	s.navigation.pendingBytes -= len(request.State)
	return request, true
}

func (s *Session) closeScriptNavigations() {
	s.navigation.mu.Lock()
	s.navigation.closed = true
	clear(s.navigation.pending)
	s.navigation.pending = nil
	s.navigation.pendingBytes = 0
	s.navigation.mu.Unlock()
}

func (s *Session) SetHistorySnapshot(urls []string, states [][]byte, index int) {
	if s == nil {
		return
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return
	}
	s.jsRT.SetHistorySnapshot(urls, states, index)
}

func (s *Session) ApplyHistoryEntry(target string, state []byte, index, length, delta int) {
	if s == nil {
		return
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return
	}
	s.jsRT.ApplyHistoryEntry(target, state, index, length, delta)
}
