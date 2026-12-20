package js

import (
	"errors"
	"strings"
	"time"

	"github.com/dop251/goja"
)

var ErrDynamicImportPending = errors.New("js: dynamic import module evaluation pending")

const asyncModuleStartHostName = "__goosieAsyncModuleStart__"

const asyncModuleSettledHostName = "__goosieAsyncModuleSettled__"

type AsyncModuleCompletionHandler func(key string, err error)

type pendingAsyncModule struct {
	key string
	err error
}

func (r *Runtime) SetAsyncModuleCompletionHandler(handler AsyncModuleCompletionHandler) {
	if r == nil {
		return
	}
	r.asyncModuleHandler = handler
}

func (r *Runtime) setupAsyncModule() {
	_ = r.vm.Set(asyncModuleStartHostName, func(call goja.FunctionCall) goja.Value {
		key := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsUndefined(call.Arguments[0]) {
			key = call.Arguments[0].String()
		}
		if key == "" {
			return goja.Undefined()
		}
		r.mu.Lock()
		if r.asyncModuleStarts == nil {
			r.asyncModuleStarts = make(map[string]time.Time)
		}
		r.asyncModuleStarts[key] = time.Now().Add(r.timeout())
		r.mu.Unlock()
		return goja.Undefined()
	})
	_ = r.vm.Set(asyncModuleSettledHostName, func(call goja.FunctionCall) goja.Value {
		key := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsUndefined(call.Arguments[0]) {
			key = call.Arguments[0].String()
		}
		if key == "" {
			return goja.Undefined()
		}
		var err error
		if len(call.Arguments) > 1 && call.Arguments[1] != nil && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			err = errors.New(asyncModuleRejectionReason(call.Arguments[1]))
		}
		r.mu.Lock()
		delete(r.asyncModuleStarts, key)
		r.pendingAsyncModules = append(r.pendingAsyncModules, pendingAsyncModule{key: key, err: err})
		r.mu.Unlock()
		return goja.Undefined()
	})
}

func asyncModuleRejectionReason(value goja.Value) string {
	text := strings.TrimSpace(value.String())
	if text == "" || text == "undefined" || text == "null" {
		return "async module evaluation rejected"
	}
	return text
}

func (r *Runtime) tickAsyncModules() bool {
	r.mu.Lock()
	handler := r.asyncModuleHandler
	r.mu.Unlock()
	work := false
	for i := 0; i < 128; i++ {
		r.mu.Lock()
		now := time.Now()
		for key, deadline := range r.asyncModuleStarts {
			if now.After(deadline) {
				delete(r.asyncModuleStarts, key)
				r.timedOut.Store(true)
				r.pendingAsyncModules = append(r.pendingAsyncModules, pendingAsyncModule{key: key, err: ErrInterrupted})
			}
		}
		if len(r.pendingAsyncModules) == 0 {
			r.mu.Unlock()
			break
		}
		job := r.pendingAsyncModules[0]
		r.pendingAsyncModules[0] = pendingAsyncModule{}
		r.pendingAsyncModules = r.pendingAsyncModules[1:]
		r.mu.Unlock()
		work = true
		if handler != nil {
			handler(job.key, job.err)
		}
	}
	return work
}
