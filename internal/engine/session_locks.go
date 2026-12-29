package engine

import "sync"

type sessionLockState struct {
	lifecycleMu    sync.RWMutex
	opMu           sync.Mutex
	jsMu           sync.Mutex
	deferredActive int32
}
