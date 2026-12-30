package browser

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

type ImageLoadContext struct {
	mu      sync.Mutex
	base    context.Context
	budget  time.Duration
	initial atomic.Bool
	loadCtx context.Context
	cancel  context.CancelFunc
}

func NewImageLoadContext(base context.Context, budget time.Duration, deferImages bool) *ImageLoadContext {
	s := &ImageLoadContext{base: base, budget: budget}
	s.initial.Store(!deferImages)
	return s
}

func (s *ImageLoadContext) Context() context.Context {
	if !s.initial.Load() {
		return s.base
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadCtx == nil || s.loadCtx.Err() != nil {
		s.loadCtx, s.cancel = context.WithTimeout(s.base, s.budget)
	}
	return s.loadCtx
}

func (s *ImageLoadContext) FinishInitial() {
	s.initial.Store(false)
}

func (s *ImageLoadContext) Cancel() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
