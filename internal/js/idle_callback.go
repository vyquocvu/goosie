package js

import (
	"sync"
	"time"

	"github.com/dop251/goja"
)

type idleEntry struct {
	callback   goja.Value
	hasTimeout bool
	deadline   time.Time
}

type idleState struct {
	mu        sync.Mutex
	callbacks map[int]idleEntry
	nextID    int
}

const idleStateKey = "__idleState__"

const idleBudget = 50 * time.Millisecond

func (r *Runtime) setupIdleCallback() {
	st := &idleState{callbacks: make(map[int]idleEntry), nextID: 1}
	_ = r.vm.Set(idleStateKey, st)

	request := func(call goja.FunctionCall) goja.Value {
		callback := call.Argument(0)
		if _, ok := goja.AssertFunction(callback); !ok {
			panic(r.vm.NewTypeError("Failed to execute 'requestIdleCallback' on 'Window': The callback provided as parameter 1 is not a function."))
		}
		entry := idleEntry{callback: callback}
		if opts, ok := call.Argument(1).(*goja.Object); ok {
			if v := opts.Get("timeout"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				if ms := v.ToInteger(); ms > 0 {
					entry.hasTimeout = true
					entry.deadline = time.Now().Add(time.Duration(ms) * time.Millisecond)
				}
			}
		}
		st.mu.Lock()
		id := st.nextID
		st.nextID++
		st.callbacks[id] = entry
		st.mu.Unlock()
		return r.vm.ToValue(id)
	}

	cancel := func(call goja.FunctionCall) goja.Value {
		id := int(call.Argument(0).ToInteger())
		st.mu.Lock()
		delete(st.callbacks, id)
		st.mu.Unlock()
		return goja.Undefined()
	}

	_ = r.vm.Set("requestIdleCallback", request)
	_ = r.vm.Set("cancelIdleCallback", cancel)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("requestIdleCallback", request)
			_ = winObj.Set("cancelIdleCallback", cancel)
		}
	}
}

func idleOf(r *Runtime) *idleState {
	v := r.vm.Get(idleStateKey)
	if v == nil || goja.IsUndefined(v) {
		return nil
	}
	st, _ := v.Export().(*idleState)
	return st
}

func (r *Runtime) HasPendingIdle() bool {
	st := idleOf(r)
	if st == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.callbacks) > 0
}

func (r *Runtime) TickIdle(now time.Time) {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return
	}
	st := idleOf(r)
	if st == nil {
		return
	}
	st.mu.Lock()
	pending := st.callbacks
	st.callbacks = make(map[int]idleEntry)
	st.mu.Unlock()
	if len(pending) == 0 {
		return
	}
	deadline := now.Add(idleBudget)
	for _, entry := range pending {
		timedOut := entry.hasTimeout && !now.Before(entry.deadline)
		limit := deadline
		if entry.hasTimeout && entry.deadline.Before(limit) {
			limit = entry.deadline
		}
		deadlineObj := r.vm.NewObject()
		_ = deadlineObj.Set("didTimeout", timedOut)
		_ = deadlineObj.Set("timeRemaining", func(goja.FunctionCall) goja.Value {
			remaining := time.Until(limit)
			if remaining < 0 {
				remaining = 0
			}
			return r.vm.ToValue(float64(remaining) / float64(time.Millisecond))
		})
		f, ok := goja.AssertFunction(entry.callback)
		if !ok {
			continue
		}
		if _, err := r.callBounded(func() (goja.Value, error) { return f(nil, deadlineObj) }); err != nil {
			return
		}
	}
}
