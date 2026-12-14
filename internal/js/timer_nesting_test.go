package js

import (
	"testing"
	"time"
)

func newTimerTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	r, err := New(Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func onlyTimer(t *testing.T, r *Runtime) *timer {
	t.Helper()
	if len(r.timers) != 1 {
		t.Fatalf("pending timers = %d, want 1", len(r.timers))
	}
	for _, tm := range r.timers {
		return tm
	}
	return nil
}

func TestNestedTimersClampZeroDelayTo4ms(t *testing.T) {
	r := newTimerTestRuntime(t)
	r.timerNesting = maxTimerNestingLevel + 1

	if err := r.Run(`setTimeout(function() {}, 0);`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := onlyTimer(t, r).interval; got != 4*time.Millisecond {
		t.Fatalf("deeply nested setTimeout(0) interval = %v, want 4ms", got)
	}
}

func TestShallowNestedTimersKeepZeroDelay(t *testing.T) {
	r := newTimerTestRuntime(t)
	r.timerNesting = maxTimerNestingLevel - 1

	if err := r.Run(`setTimeout(function() {}, 0);`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := onlyTimer(t, r).interval; got != 0 {
		t.Fatalf("shallow nested setTimeout(0) interval = %v, want 0", got)
	}
}

func TestNestedIntervalClampsTo4ms(t *testing.T) {
	r := newTimerTestRuntime(t)
	r.timerNesting = maxTimerNestingLevel + 1

	if err := r.Run(`setInterval(function() {}, 0);`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := onlyTimer(t, r).interval; got != 4*time.Millisecond {
		t.Fatalf("deeply nested setInterval(0) interval = %v, want 4ms", got)
	}
}

func TestTickFiresAllDueTimersInOneTick(t *testing.T) {
	r := newTimerTestRuntime(t)
	if err := r.Run(`
		window.__order = [];
		setTimeout(function() { window.__order.push('a'); }, 0);
		setTimeout(function() { window.__order.push('b'); }, 0);
		setTimeout(function() {
			window.__order.push('c');
			setTimeout(function() { window.__order.push('late'); }, 0);
		}, 0);
		var iv = setInterval(function() { window.__order.push('i'); clearInterval(iv); }, 5);
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if !r.Tick() {
		t.Fatal("Tick fired no timer")
	}
	order := windowOrder(t, r)
	want := "a,b,c,i"
	if order != want {
		t.Fatalf("one Tick fired %q, want %q (all due timers in schedule order, interval once, callback-scheduled timer held)", order, want)
	}
	if !r.Tick() {
		t.Fatal("second Tick fired no timer")
	}
	if order := windowOrder(t, r); order != "a,b,c,i,late" {
		t.Fatalf("after second Tick order = %q, want the callback-scheduled timer last", order)
	}
}

func windowOrder(t *testing.T, r *Runtime) string {
	t.Helper()
	v, err := r.vm.RunString(`window.__order.join(',')`)
	if err != nil {
		t.Fatalf("read order: %v", err)
	}
	return v.String()
}

func TestTimerCallbackPropagatesNestingLevel(t *testing.T) {
	r := newTimerTestRuntime(t)

	if err := r.Run(`
		setTimeout(function() {
			setTimeout(function() {}, 0);
		}, 0);
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !r.Tick() {
		t.Fatal("root timer did not fire")
	}

	probe := onlyTimer(t, r)
	if probe.nesting != 2 {
		t.Fatalf("nested timer nesting = %d, want 2", probe.nesting)
	}
	if probe.interval != 0 {
		t.Fatalf("nested timer interval = %v, want 0 at level 2", probe.interval)
	}
}
