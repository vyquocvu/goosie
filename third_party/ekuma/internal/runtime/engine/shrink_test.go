// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// TestArrayStorageShrinks tests that removing most elements of an array gives up the storage
// that they used.
func TestArrayStorageShrinks(t *testing.T) {
	const fill = `var a = []; for (var i = 0; i < 10000; i++) a.push(i);`
	tests := []struct {
		name   string
		remove string
	}{
		{
			name:   "length",
			remove: `a.length = 10;`,
		},
		{
			name:   "pop",
			remove: `while (a.length > 10) a.pop();`,
		},
		{
			name:   "shift",
			remove: `while (a.length > 10) a.shift();`,
		},
		{
			name:   "splice",
			remove: `a.splice(5, a.length - 10);`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cx := newTestContext(t)
			v, err := runScript(cx, tt.name, fill+tt.remove+`a`)
			if err != nil {
				t.Fatalf("runScript: %v", err)
			}
			if got := heap.ElementCount(v); got != 10 {
				t.Fatalf("got %d elements, want 10", got)
			}
			if got := engine.ElementStorage(v); got > 100 {
				t.Errorf("got storage for %d elements, want at most 100", got)
			}
		})
	}
}

// TestShiftedStorageAfterTruncation tests that the storage that shift leaves unused before the
// elements of an array still counts after a truncation that leaves the end of the storage unused.
func TestShiftedStorageAfterTruncation(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "truncation", `
		var a = new Array(2000000).fill(0);
		for (var i = 0; i < 20000; i++) a.shift();
		a.length = 800000;
		a;
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := engine.ElementStorage(v), 2000000; got != want {
		t.Errorf("got storage for %d elements, want %d", got, want)
	}
}

// TestStackReleased tests that a call with many arguments does not keep its stack slots
// after it returns to Go, and that the stack keeps as many slots as a new one has.
func TestStackReleased(t *testing.T) {
	const args = 1 << 18
	cx := newTestContext(t)
	if _, err := runScript(cx, "apply", `function f() {} f.apply(null, new Array(262144).fill(0));`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	got := engine.StackSize(cx)
	if got >= args {
		t.Errorf("got %d stack slots, want fewer than %d", got, args)
	}
	// The checks of the interpreter drop the stack between calls into the engine.
	if engine.ValidateExec {
		return
	}
	// An idle stack is given up when the call returns, so the next call's size is read during the call.
	var next int
	readNext := cx.NewFunction("size", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		next = engine.StackSize(cx)
		return heap.Undefined
	})
	if _, err := cx.HostCall(readNext, heap.Undefined, nil); err != nil {
		t.Fatalf("HostCall: %v", err)
	}
	fresh, _ := engine.NewExecutionContext(nil)
	var want int
	size := fresh.NewFunction("size", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		want = engine.StackSize(cx)
		return heap.Undefined
	})
	if _, err := fresh.HostCall(size, heap.Undefined, nil); err != nil {
		t.Fatalf("HostCall: %v", err)
	}
	if next < want {
		t.Errorf("got %d stack slots on next call, want at least %d as a new stack has", next, want)
	}
}

// TestJobQueueReleased tests that the job queue gives up its storage once many jobs ran.
func TestJobQueueReleased(t *testing.T) {
	const jobs = 10000
	cx := newTestContext(t)
	if _, err := runScript(cx, "jobs", `for (var i = 0; i < 10000; i++) Promise.resolve().then(() => {});`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.JobStorage(cx); got >= jobs {
		t.Errorf("got storage for %d jobs, want fewer than %d", got, jobs)
	}
}

// TestEvalCacheBudget tests that eval caches medium sources, skips oversized ones, and evicts
// older entries once total cached source bytes exceed the budget.
func TestEvalCacheBudget(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "oversized", `
		var huge = '/*' + 'a'.repeat(140000) + '*/0';
		(0, eval)(huge);
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.EvalCacheLen(cx); got != 0 {
		t.Errorf("eval cache has %d entries after oversized eval, want 0", got)
	}
	if _, err := runScript(cx, "medium", `
		var med = '/*' + 'a'.repeat(6000) + '*/0';
		(0, eval)(med);
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.EvalCacheLen(cx); got != 1 {
		t.Errorf("eval cache has %d entries after 6 KB eval, want 1", got)
	}
	if _, err := runScript(cx, "budget", `
		var pad = '0,'.repeat(30000);
		for (var i = 0; i < 10; i++) (0, eval)('([' + pad + i + '])');
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.EvalCacheLen(cx); got < 1 || got > 5 {
		t.Errorf("eval cache has %d entries after 10 distinct 60 KB evals, want 1..5", got)
	}
}

// TestFuncCacheBudget tests that new Function caches medium bodies, skips oversized ones, and
// evicts older entries once total cached source bytes exceed the budget.
func TestFuncCacheBudget(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "oversized", `
		var huge = '/*' + 'a'.repeat(140000) + '*/return 0;';
		new Function(huge)();
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.FuncCacheLen(cx); got != 0 {
		t.Errorf("func cache has %d entries after oversized Function, want 0", got)
	}
	if _, err := runScript(cx, "medium", `
		var med = '/*' + 'a'.repeat(6000) + '*/return 0;';
		new Function(med)();
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.FuncCacheLen(cx); got != 1 {
		t.Errorf("func cache has %d entries after 6 KB Function, want 1", got)
	}
	if _, err := runScript(cx, "budget", `
		var pad = '0,'.repeat(30000);
		for (var i = 0; i < 10; i++) new Function('return [' + pad + i + '];')();
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.FuncCacheLen(cx); got < 1 || got > 5 {
		t.Errorf("func cache has %d entries after 10 distinct 60 KB Functions, want 1..5", got)
	}
}

// TestRegExpCacheBudget tests that RegExp compilation caches medium patterns, skips oversized
// ones, and evicts older entries once total cached key bytes exceed the budget.
func TestRegExpCacheBudget(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "oversized", `new RegExp('a'.repeat(140000));`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.RegExpCacheLen(cx); got != 0 {
		t.Errorf("regexp cache has %d entries after oversized pattern, want 0", got)
	}
	if _, err := runScript(cx, "medium", `new RegExp('a'.repeat(5000));`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.RegExpCacheLen(cx); got != 1 {
		t.Errorf("regexp cache has %d entries after 5 KB pattern, want 1", got)
	}
	if _, err := runScript(cx, "budget", `
		var pad = 'a'.repeat(60000);
		for (var i = 0; i < 10; i++) new RegExp('x' + i + pad);
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.RegExpCacheLen(cx); got < 1 || got > 5 {
		t.Errorf("regexp cache has %d entries after 10 distinct 60 KB patterns, want 1..5", got)
	}
}

// TestRegExpCacheCompiledByteSizeBudget tests that regExpCache accounts for compiled bytecode
// size so patterns with large compiled programs cannot exceed the cache byte budget.
func TestRegExpCacheCompiledByteSizeBudget(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "compiled_budget", `
		var body = "(\\p{L}|\\p{N})".repeat(30);
		for (var i = 0; i < 20; i++) {
			new RegExp("^p" + i + body + "$", "u");
		}
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.RegExpCacheBytes(cx); got > engine.MaxRegExpCacheBytes {
		t.Errorf("regexp cache bytes = %d, want <= %d", got, engine.MaxRegExpCacheBytes)
	}
	if got := engine.RegExpCacheLen(cx); got >= 20 {
		t.Errorf("regexp cache has %d entries after 20 large compiled patterns, want eviction", got)
	}
}

// TestPrivateShapeShrinksOnDelete tests that deleting most properties of a private-shaped
// object releases its Order and Table capacity.
func TestPrivateShapeShrinksOnDelete(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "delete", `
		var cache = {};
		for (var i = 0; i < 2000; i++) cache['k' + i] = i;
		for (var i = 0; i < 2000; i++) delete cache['k' + i];
		cache;
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.PrivateOrderCap(v); got >= 100 {
		t.Errorf("private shape Order cap = %d after deleting all keys, want < 100", got)
	}
}

func TestIdleFramesAndNativesShrink(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "deep-js", `
		function rec(n) { return n <= 0 ? 0 : 1 + rec(n - 1); }
		rec(3000);
	`); err != nil {
		t.Fatalf("runScript(deep-js): %v", err)
	}
	if _, err := runScript(cx, "shallow", "rec(1)"); err != nil {
		t.Fatal(err)
	}
	if fc, _ := engine.FrameCaps(cx); fc <= 2048 {
		t.Errorf("frames cap after one shallow call = %d, want > 2048", fc)
	}

	var self *heap.Object
	fn := cx.NewFunction("deepNative", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		n := int(args[0].Number())
		if n <= 0 {
			return heap.Number(0)
		}
		return cx.Call(self, heap.Undefined, heap.Number(float64(n-1)))
	})
	self = fn.Object()
	if _, err := cx.HostCall(fn, heap.Undefined, []heap.Value{heap.Number(200)}); err != nil {
		t.Fatalf("HostCall(deepNative): %v", err)
	}
	fc, nc := engine.FrameCaps(cx)
	if fc > 2048 {
		t.Errorf("frames cap after two shallow calls = %d, want <= 2048", fc)
	}
	if nc < 200 || nc > 2048 {
		t.Errorf("idle natives cap = %d, want 200..2048", nc)
	}
}
