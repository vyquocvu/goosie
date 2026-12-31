package js

import (
	"slices"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupTimers() {
	setTimeout := func(callback goja.Value, delay goja.Value) int {
		ms := int64(0)
		if delay != nil && !goja.IsUndefined(delay) && !goja.IsNull(delay) {
			ms = delay.ToInteger()
		}
		if ms < 0 {
			ms = 0
		}
		nesting := r.timerNesting + 1
		if nesting > maxTimerNestingLevel && ms < nestedTimerMinDelayMS {
			ms = nestedTimerMinDelayMS
		}
		r.nextTimerID++
		id := r.nextTimerID
		r.timers[id] = &timer{
			id:         id,
			callback:   callback,
			interval:   time.Duration(ms) * time.Millisecond,
			nextFire:   time.Now().Add(time.Duration(ms) * time.Millisecond),
			repeat:     false,
			fromDefer:  r.inDeferScript,
			beforeLoad: r.readyState() != ReadyComplete,
			nesting:    nesting,
		}
		return id
	}

	setInterval := func(callback goja.Value, delay goja.Value) int {
		ms := int64(0)
		if delay != nil && !goja.IsUndefined(delay) && !goja.IsNull(delay) {
			ms = delay.ToInteger()
		}
		if ms < 1 {
			ms = 1
		}
		nesting := r.timerNesting + 1
		if nesting > maxTimerNestingLevel && ms < nestedTimerMinDelayMS {
			ms = nestedTimerMinDelayMS
		}
		r.nextTimerID++
		id := r.nextTimerID
		r.timers[id] = &timer{
			id:         id,
			callback:   callback,
			interval:   time.Duration(ms) * time.Millisecond,
			nextFire:   time.Now().Add(time.Duration(ms) * time.Millisecond),
			repeat:     true,
			fromDefer:  r.inDeferScript,
			beforeLoad: r.readyState() != ReadyComplete,
			nesting:    nesting,
		}
		return id
	}

	clearTimeout := func(id int) {
		delete(r.timers, id)
	}

	clearInterval := func(id int) {
		delete(r.timers, id)
	}

	_ = r.vm.Set("setTimeout", setTimeout)
	_ = r.vm.Set("setInterval", setInterval)
	_ = r.vm.Set("clearTimeout", clearTimeout)
	_ = r.vm.Set("clearInterval", clearInterval)

	win := r.vm.Get("window").(*goja.Object)
	_ = win.Set("setTimeout", setTimeout)
	_ = win.Set("setInterval", setInterval)
	_ = win.Set("clearTimeout", clearTimeout)
	_ = win.Set("clearInterval", clearInterval)
}

func (r *Runtime) QueueTask(callback func()) int {
	if r == nil || callback == nil {
		return 0
	}
	wrapped := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		callback()
		return goja.Undefined()
	})
	r.nextTimerID++
	id := r.nextTimerID
	r.timers[id] = &timer{id: id, callback: wrapped, nextFire: time.Now()}
	return id
}

func (r *Runtime) runTimerCallback(next *timer) error {
	previous := r.timerNesting
	r.timerNesting = next.nesting
	defer func() { r.timerNesting = previous }()
	if fn, ok := goja.AssertFunction(next.callback); ok {
		_, err := r.callBounded(func() (goja.Value, error) { return fn(nil) })
		return err
	}
	return nil
}

func (r *Runtime) TickDeferredTimer() bool {
	var next *timer
	for _, candidate := range r.timers {
		if !candidate.fromDefer || time.Now().Before(candidate.nextFire) {
			continue
		}
		if next == nil || candidate.nextFire.Before(next.nextFire) ||
			(candidate.nextFire.Equal(next.nextFire) && candidate.id < next.id) {
			next = candidate
		}
	}
	if next == nil {
		return false
	}
	if next.repeat {
		next.nextFire = time.Now().Add(next.interval)
		next.fromDefer = false
	} else {
		delete(r.timers, next.id)
	}
	next.beforeLoad = false
	if err := r.runTimerCallback(next); err != nil {
		return true
	}
	_ = r.drainMicrotasks()
	return true
}

func (r *Runtime) Tick() bool {
	r.svgStartAllTimelines()
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	r.drainPendingPerf()
	r.drainEventSources()
	r.DrainFetchCallbacks()
	r.DrainWSEvents()
	r.DrainWorkerMessages()
	r.DrainServiceWorkerEvents()
	r.DrainBroadcastEvents()
	r.DrainMessagePortEvents()
	if err := r.drainMicrotasks(); err != nil {
		return false
	}
	if r.mutations != r.slotLastFullScanMutations {
		r.slotFullRescanPending = true
		r.reconcileSlotChanges()
		_ = r.drainMicrotasks()
	}
	r.flushIFrameLoads()
	r.tickAsyncModules()
	if r.tickDynamicImports() {
		_ = r.drainMicrotasks()
		return true
	}
	if r.tickDynamicScripts() {
		return true
	}
	if r.tickDynamicLinks() {
		return true
	}
	if r.tickIFrameChildren() {
		return true
	}
	now := time.Now()
	var due []*timer
	for _, candidate := range r.timers {
		if now.Before(candidate.nextFire) {
			continue
		}
		due = append(due, candidate)
	}
	if len(due) == 0 {
		return false
	}
	slices.SortFunc(due, func(a, b *timer) int {
		if a.nextFire.Before(b.nextFire) {
			return -1
		}
		if b.nextFire.Before(a.nextFire) {
			return 1
		}
		switch {
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	for _, next := range due {
		if r.timers[next.id] != next {
			continue
		}
		if next.repeat {
			next.nextFire = now.Add(next.interval)
		} else {
			delete(r.timers, next.id)
		}
		next.beforeLoad = false
		if err := r.runTimerCallback(next); err != nil {
			return true
		}
		if err := r.drainMicrotasks(); err != nil {
			return true
		}
		r.flushIFrameLoads()
	}
	return true
}

func (r *Runtime) PendingLoadTimerDelay() (time.Duration, bool) {
	if r == nil {
		return 0, false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return 0, false
	}
	var best time.Duration
	found := false
	consider := func(d time.Duration, ok bool) {
		if ok && (!found || d < best) {
			best, found = d, true
		}
	}
	for _, t := range r.timers {
		if t.beforeLoad {
			consider(time.Until(t.nextFire), true)
		}
	}
	r.eachIFrameChild(func(child *Runtime) bool {
		consider(child.PendingLoadTimerDelay())
		return false
	})
	return best, found
}

func (r *Runtime) eachIFrameChild(visit func(*Runtime) bool) {
	if len(r.iframeChildRuntimes) == 0 {
		return
	}
	var walk func(*dom.Node) bool
	walk = func(node *dom.Node) bool {
		if node == nil {
			return false
		}
		if node.Element() && node.Data == "iframe" {
			if child := r.iframeChildRuntimes[node]; child != nil && visit(child) {
				return true
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	if r.domDoc != nil {
		walk(&r.domDoc.Node)
	}
}

func (r *Runtime) tickIFrameChildren() bool {
	work := false
	r.eachIFrameChild(func(child *Runtime) bool {
		if child.Tick() {
			work = true
			return true
		}
		return false
	})
	return work
}

func (r *Runtime) TickIFrameRAF(timestamp time.Time) {
	if r == nil {
		return
	}
	r.eachIFrameChild(func(child *Runtime) bool {
		if child.HasPendingRAF() {
			child.TickRAF(timestamp)
		}
		child.TickIFrameRAF(timestamp)
		return false
	})
}
