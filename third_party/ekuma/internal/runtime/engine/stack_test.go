// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"runtime"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// TestIdleStacksReused tests that a VM gives up its stack when a call from Go returns, and that
// calls into VMs take the stacks given up before instead of allocating.
func TestIdleStacksReused(t *testing.T) {
	if engine.ValidateExec {
		t.Skip("the checks of the interpreter allocate")
	}
	a, b := newTestContext(t), newTestContext(t)
	fa, err := runScript(a, "a", `(function (x) { return x + 1; })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	fb, err := runScript(b, "b", `(function (x) { return x + 2; })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	args := []heap.Value{heap.Number(1)}
	// Each call takes the stack that the call into the other VM gave up.
	call := func() {
		a.HostCall(fa, heap.Undefined, args)
		b.HostCall(fb, heap.Undefined, args)
	}
	call()
	if got := engine.StackSize(a); got != 0 {
		t.Errorf("got %d stack slots after the call returned, want 0", got)
	}
	if got := testing.AllocsPerRun(100, call); got != 0 {
		t.Errorf("calls into two VMs allocated %v times, want 0", got)
	}
}

// TestIdleStacksAcrossGoroutines tests VMs on parallel goroutines that give up their stacks and
// take the ones that other VMs gave up.
func TestIdleStacksAcrossGoroutines(t *testing.T) {
	const (
		goroutines = 8
		rounds     = 10
		calls      = 10
		depth      = 20
	)
	// f(n, k) returns k * (1 + n * (n + 1) / 2) through n nested calls, each with a closure over
	// its registers, or throws k from the innermost call when k is negative.
	const src = `(function f(n, k) {
		if (n === 0) {
			if (k < 0) throw k;
			return k;
		}
		var add = function () { return n * k; };
		return f(n - 1, k) + add();
	})`
	var wg sync.WaitGroup
	for g := range goroutines {
		wg.Go(func() {
			for r := range rounds {
				cx, _ := engine.NewExecutionContext(nil)
				f, err := runScript(cx, "f", src)
				if err != nil {
					t.Errorf("runScript: %v", err)
					return
				}
				for c := range calls {
					k := float64(g*10000 + r*100 + c)
					if c%2 == 1 {
						k = -k
					}
					v, err := cx.HostCall(f, heap.Undefined, []heap.Value{heap.Number(depth), heap.Number(k)})
					if k >= 0 {
						if want := k * (1 + depth*(depth+1)/2); err != nil || v.Number() != want {
							t.Errorf("f(%d, %v): got %v, %v, want %v", depth, k, v.Number(), err, want)
						}
					} else if ex, ok := errors.AsType[*heap.Error](err); !ok || ex.Value.Number() != k {
						t.Errorf("f(%d, %v): got %v, want a throw of %v", depth, k, err, k)
					}
					// Another goroutine may take the stack that the call gave up.
					runtime.Gosched()
				}
			}
		})
	}
	wg.Wait()
}
