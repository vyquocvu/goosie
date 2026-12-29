package engine

import "sync"

type scriptErrorState struct {
	scriptErrMu        sync.Mutex
	scriptErrs         []ScriptError
	scriptErrTotal     int
	scriptTimeoutTotal int
}
