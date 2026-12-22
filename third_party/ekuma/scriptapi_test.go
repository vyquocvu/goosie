// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/limits"
	_ "github.com/hajimehoshi/ekuma/intl"
)

// toString converts v to a string the way the JavaScript function String does.
func toString(t *testing.T, vm *ekuma.VM, v ekuma.Value) string {
	t.Helper()
	s, err := vm.Global().Call(t.Context(), "String", v)
	if err != nil {
		t.Fatalf("String: %v", err)
	}
	return s.String()
}

// allocsPerIteration measures the cost of one loop iteration in fn, excluding the call itself.
func allocsPerIteration(t *testing.T, fn ekuma.Value) float64 {
	t.Helper()
	// The VM periodically reads the GC cycle count when returning to Go.
	// Keep the first read's allocations out of both measurements.
	metrics.Read([]metrics.Sample{
		{
			Name: "/gc/cycles/total:gc-cycles",
		},
	})

	ctx := t.Context()
	allocs := func(n int) float64 {
		return testing.AllocsPerRun(10, func() {
			if _, err := fn.Invoke(ctx, n); err != nil {
				t.Fatal(err)
			}
		})
	}
	const n = 100
	return (allocs(n) - allocs(0)) / n
}

// TestAllocationsPerOperation covers the number of allocations of common operations.
func TestAllocationsPerOperation(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes the number of allocations")
	}
	if validateEnabled {
		t.Skip("the checks of the interpreter change the number of allocations")
	}
	tests := []struct {
		name  string
		setup string
		body  string
		want  float64
	}{
		{
			name:  "arrow function capturing this and a parameter",
			setup: `var o = {x: 1, m(a) { return () => this.x + a; }};`,
			body:  `o.m(1);`,
			want:  1,
		},
		{
			name:  "closure capturing four parameters",
			setup: `function mk(a, b, c, d) { return function () { return a + b + c + d; }; }`,
			body:  `mk(1, 2, 3, 4);`,
			want:  1,
		},
		{
			name:  "spread of an array",
			setup: `var src = []; for (var j = 0; j < 16; j++) src.push(j);`,
			body:  `[...src];`,
			want:  2,
		},
		{
			name:  "spread of an object into a literal",
			setup: `var src = {a: 1, b: 2, c: 3, d: 4};`,
			body:  `({...src});`,
			want:  2,
		},
		{
			name:  "map",
			setup: `var src = []; for (var j = 0; j < 16; j++) src.push(j);`,
			body:  `src.map(x => x);`,
			want:  2,
		},
		{
			name:  "map of a long array of integers",
			setup: `var src = []; for (var j = 0; j < 200; j++) src.push(j);`,
			body:  `src.map(x => x);`,
			want:  3,
		},
		{
			name: "push onto an empty array",
			body: `var a = []; for (var j = 0; j < 16; j++) a.push(j);`,
			want: 3,
		},
		{
			name: "mixed array after its first growth",
			body: `var a = []; for (var j = 0; j < 5; j++) a[j] = j; a[5] = "x";`,
			want: 2,
		},
		{
			name:  "concatenation of two long strings",
			setup: `var a = "a".repeat(40), b = "b".repeat(40);`,
			body:  `a + b;`,
			want:  2,
		},
		{
			name: "repeated String.prototype.concat with a ten-byte result",
			body: `"abcd".concat("efghij");`,
			want: 0,
		},
		{
			name:  "template literal",
			setup: `var a = "0123456";`,
			body:  "`x${a}x${a}x${a}x${a}x${a}x${a}x${a}x${a}x${a}x${a}`;",
			want:  2,
		},
		{
			name:  "stores into an array filled from the end",
			setup: `var a = []; for (var j = 199; j >= 0; j--) a[j] = j;`,
			body:  `for (var j = 0; j < 200; j++) a[j] = j;`,
			want:  0,
		},
		{
			name:  "compound assignments to elements with large indices",
			setup: `var a = new Array(3000).fill(0);`,
			body:  `a[2000] += 1; a[2001]++;`,
			want:  0,
		},
		{
			name:  "construction of instances whose properties differ after the first",
			setup: `function V(k) { this.a = 1; if (k) { this.b = 1; this.c = 1; this.d = 1; this.e = 1; this.f = 1; } else { this.f = 1; this.e = 1; this.d = 1; this.c = 1; this.b = 1; } }`,
			body:  `new V(0); new V(1);`,
			want:  2,
		},
		{
			name:  "construction of an instance of a subclass",
			setup: `class P { constructor(x, y) { this.x = x; this.y = y; } } class Q extends P { constructor(x) { super(x, 2); } }`,
			body:  `new Q(1);`,
			want:  1,
		},
		{
			name:  "for-in over an array",
			setup: `var src = [], s = 0; for (var j = 0; j < 16; j++) src.push(j);`,
			body:  `for (var k in src) s += src[k];`,
			want:  1,
		},
		{
			name:  "for-in over an object with index keys",
			setup: `var src = {x: 0}, s = 0; for (var j = 0; j < 16; j++) src[j] = j;`,
			body:  `for (var k in src) s += src[k];`,
			want:  2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			src := tt.setup + "\n(function(n) { for (var i = 0; i < n; i++) { " + tt.body + " } })"
			fn, err := runScript(t.Context(), &vm, tt.name, src)
			if err != nil {
				t.Fatalf("runScript: %v", err)
			}
			if got := allocsPerIteration(t, fn); got != tt.want {
				t.Errorf("allocations per operation: got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestStringsOfAnotherRealmAllocateNothing covers reads of the properties of strings that another
// realm made: they allocate nothing.
func TestStringsOfAnotherRealmAllocateNothing(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes the number of allocations")
	}
	if validateEnabled {
		t.Skip("the checks of the interpreter change the number of allocations")
	}
	ctx := t.Context()
	var vm ekuma.VM
	// Intern the strings in the initial realm before using them in another realm.
	if _, err := runScript(ctx, &vm, "intern", `["lengths", "a longer string"]`); err != nil {
		t.Fatal(err)
	}
	fn, err := runScriptInRealm(ctx, vm.NewRealm(), "read", `(function(n) {
		var r = 0;
		for (var i = 0; i < n; i++) {
			r += "lengths".indexOf("t") + "a longer string"[i % 15].length;
			if ("lengths"[20] === undefined && "a longer string"[20] === undefined) {
				r++;
			}
		}
		return r;
	})`)
	if err != nil {
		t.Fatal(err)
	}
	if got := allocsPerIteration(t, fn); got != 0 {
		t.Errorf("allocations per iteration: got %v, want 0", got)
	}
}

// TestAppendedStringsToGo covers strings that a script builds by appending to one string:
// each one that reached Go keeps its contents while the script appends further.
func TestAppendedStringsToGo(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	fn, err := runScript(ctx, &vm, "append", `(function() {
		var r = "";
		return function(s) { r += s; return r; };
	})()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	var got []string
	for range 100 {
		v, err := fn.Invoke(ctx, "ab")
		if err != nil {
			t.Fatalf("Invoke: %v", err)
		}
		got = append(got, v.String())
	}
	for i, s := range got {
		if want := strings.Repeat("ab", i+1); s != want {
			t.Errorf("string %d: got %q, want %q", i, s, want)
		}
	}
}

// TestPrependedStringsToGo covers strings that a script builds by prepending to one string:
// each one has its contents when it reaches Go, even after the script prepended further.
func TestPrependedStringsToGo(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	fn, err := runScript(ctx, &vm, "prepend", `(function() {
		var r = "";
		return function(s) { r = s + r; return r; };
	})()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	var got []ekuma.Value
	for range 100 {
		v, err := fn.Invoke(ctx, "ab")
		if err != nil {
			t.Fatalf("Invoke: %v", err)
		}
		got = append(got, v)
	}
	for i, v := range got {
		if s, want := v.String(), strings.Repeat("ab", i+1); s != want {
			t.Errorf("string %d: got %q, want %q", i, s, want)
		}
	}
}

// TestAtomicsWaitAsyncTimeout checks that a finite timeout resolves the promise with
// "timed-out" when the jobs run after it expired.
func TestAtomicsWaitAsyncTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		_, err := runScript(t.Context(), &vm, "wait", `
			var log = [];
			var ia = new Int32Array(new SharedArrayBuffer(16));
			Atomics.waitAsync(ia, 0, 0, 1).value.then(r => log.push("short " + r));
			Atomics.waitAsync(ia, 0, 0).value.then(r => log.push("long " + r));
		`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		// The fake clock of the bubble reaches the deadline.
		time.Sleep(time.Millisecond)
		v, err := runScript(t.Context(), &vm, "expire", `log.join()`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), ""; got != want {
			t.Errorf("log before the jobs ran: got %q, want %q", got, want)
		}
		// The timed-out waiter is no longer in the list.
		v, err = runScript(t.Context(), &vm, "notify", `String(Atomics.notify(ia, 0))`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), "1"; got != want {
			t.Errorf("notify: got %q, want %q", got, want)
		}
		v, err = runScript(t.Context(), &vm, "log", `log.join()`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), "short timed-out,long ok"; got != want {
			t.Errorf("log: got %q, want %q", got, want)
		}
	})
}

// TestAtomicsWaitAsyncManyWaiters checks that the waiters of one index are added and woken in
// time linear in their number, in order.
func TestAtomicsWaitAsyncManyWaiters(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), linearTimeDeadline())
	defer cancel()
	v, err := runScript(ctx, &vm, "wait", `
		var log = [];
		var ia = new Int32Array(new SharedArrayBuffer(16));
		for (var i = 0; i < 80000; i++) {
			let n = i;
			Atomics.waitAsync(ia, 0, 0).value.then(() => { if (n < 3 || n >= 79998) log.push(n); });
		}
		[Atomics.notify(ia, 0, 2), Atomics.notify(ia, 0, 1), Atomics.notify(ia, 0)].join();
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "2,1,79997"; got != want {
		t.Errorf("notify results: got %q, want %q", got, want)
	}
	v, err = runScript(ctx, &vm, "log", `log.join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "0,1,2,79998,79999"; got != want {
		t.Errorf("woken waiters: got %q, want %q", got, want)
	}
}

// TestAtomicsWaitAsyncTimeoutsAmongWaiters checks that waiters that time out leave their list
// and the others are woken in order.
func TestAtomicsWaitAsyncTimeoutsAmongWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		_, err := runScript(t.Context(), &vm, "wait", `
			var log = [];
			var ia = new Int32Array(new SharedArrayBuffer(16));
			for (var i = 0; i < 200; i++) {
				let n = i;
				// Every third waiter times out.
				Atomics.waitAsync(ia, 0, 0, i % 3 == 0 ? 1 : Infinity).value.then(r => { if (r == "ok") log.push(n); });
			}
		`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		// The fake clock of the bubble reaches the deadline, and the next run expires the waiters.
		time.Sleep(time.Millisecond)
		if _, err := runScript(t.Context(), &vm, "expire", ``); err != nil {
			t.Fatalf("runScript: %v", err)
		}
		// The waiters added after the timeouts sweep the list.
		v, err := runScript(t.Context(), &vm, "notify", `
			for (var i = 200; i < 300; i++) {
				let n = i;
				Atomics.waitAsync(ia, 0, 0).value.then(() => log.push(n));
			}
			String(Atomics.notify(ia, 0, 5));
		`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), "5"; got != want {
			t.Errorf("first notify: got %q, want %q", got, want)
		}
		// 133 of the first 200 waiters stay, and 100 more come after them.
		v, err = runScript(t.Context(), &vm, "rest", `String(Atomics.notify(ia, 0))`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), "228"; got != want {
			t.Errorf("second notify: got %q, want %q", got, want)
		}
		v, err = runScript(t.Context(), &vm, "log", `log.slice(0, 5).join() + " " + log.slice(128, 135).join() + " " + log.length`)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if got, want := v.String(), "1,2,4,5,7 193,194,196,197,199,200,201 233"; got != want {
			t.Errorf("woken waiters: got %q, want %q", got, want)
		}
	})
}

// linearTimeDeadline returns a deadline that linear handling meets by far and quadratic handling
// misses. It allows more time on wasm, where execution is slower.
func linearTimeDeadline() time.Duration {
	if runtime.GOARCH == "wasm" {
		return 30 * time.Second
	}
	return 5 * time.Second
}

// skipAgents skips a test that runs agents on several goroutines, which a single thread cannot.
func skipAgents(t *testing.T) {
	t.Helper()
	if runtime.GOARCH == "wasm" {
		t.Skip("agents need threads")
	}
}

// runIn runs src in a new VM on another goroutine, with the global sab sharing the data block of
// the SharedArrayBuffer v, and returns the result as a string.
func runIn(t *testing.T, v ekuma.Value, src string) string {
	t.Helper()
	blk := v.SharedDataBlock()
	var got string
	var err error
	var wg sync.WaitGroup
	wg.Go(func() {
		var vm ekuma.VM
		if err = vm.Global().Set(t.Context(), "sab", blk); err != nil {
			return
		}
		var r ekuma.Value
		r, err = runScript(context.Background(), &vm, "agent", src)
		got = r.String()
	})
	wg.Wait()
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	return got
}

func TestAtomicsWaitCannotBlock(t *testing.T) {
	var vm ekuma.VM
	vm.SetCanBlock(true)
	vm.SetCanBlock(false)
	got := run(t, &vm, `try { Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0); "returned"; } catch (e) { e.constructor.name; }`)
	if want := "TypeError"; got != want {
		t.Errorf("Atomics.wait: got %s, want %s", got, want)
	}
}

func TestSharedArrayBufferSliceSameDataBlock(t *testing.T) {
	var vm ekuma.VM
	source, err := runScript(t.Context(), &vm, "source", `
		const source = new SharedArrayBuffer(4);
		const bytes = new Uint8Array(source);
		bytes.set([10, 20, 30, 40]);
		source.constructor = { [Symbol.species]: function () { return alias; } };
		source;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(t.Context(), "alias", source.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}
	_, err = source.Call(t.Context(), "slice", 1, 3)
	var ex *ekuma.ScriptError
	if !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "TypeError") {
		t.Errorf("slice: got %v, want a TypeError", err)
	}
	if got, want := run(t, &vm, `bytes.join()`), "10,20,30,40"; got != want {
		t.Errorf("source bytes after slice: got %s, want %s", got, want)
	}
}

func TestRealmValueOfSharedDataBlock(t *testing.T) {
	var vm ekuma.VM
	source, err := runScript(t.Context(), &vm, "source", `new SharedArrayBuffer(4)`)
	if err != nil {
		t.Fatal(err)
	}
	realm := vm.NewRealm()
	buf := realm.ValueOf(source.SharedDataBlock())
	if got, err := buf.Get(t.Context(), "byteLength"); err != nil || !got.Equal(vm.ValueOf(4)) {
		t.Errorf("byteLength: got %v, %v, want 4", got, err)
	}
	ctor, err := realm.Global().Get(t.Context(), "SharedArrayBuffer")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := buf.InstanceOf(t.Context(), ctor); err != nil || !ok {
		t.Errorf("InstanceOf: got %v, %v, want true", ok, err)
	}
}

func TestSharedDataBlockOfNonShared(t *testing.T) {
	var vm ekuma.VM
	ab, err := runScript(t.Context(), &vm, "ab", `new ArrayBuffer(4)`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		r := recover()
		var verr *ekuma.ValueError
		if err, ok := r.(error); !ok || !errors.As(err, &verr) {
			t.Errorf("SharedDataBlock of an ArrayBuffer: got panic %v, want a *ValueError", r)
		}
	}()
	ab.SharedDataBlock()
}

func TestAtomicsWaitInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		vm.SetCanBlock(true)
		sab, err := runScript(t.Context(), &vm, "setup", `var ta = new Int32Array(new SharedArrayBuffer(4)); ta.buffer`)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := runScript(ctx, &vm, "wait", `Atomics.wait(ta, 0, 0)`); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("runScript: got %v, want %v", err, context.DeadlineExceeded)
		}
		// The interrupted wait left its waiter list.
		if got, want := runIn(t, sab, `String(Atomics.notify(new Int32Array(sab), 0))`), "0"; got != want {
			t.Errorf("Atomics.notify: got %s, want %s", got, want)
		}
	})
}

func TestAtomicsWaitAsyncNotifiedByAnotherVM(t *testing.T) {
	skipAgents(t)
	var vm ekuma.VM
	sab, err := runScript(t.Context(), &vm, "wait", `
globalThis.result = "pending";
const sab = new SharedArrayBuffer(8);
Atomics.waitAsync(new Int32Array(sab), 1, 0).value.then(v => { result = v; });
sab`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := runIn(t, sab, `String(Atomics.notify(new Int32Array(sab), 1))`), "1"; got != want {
		t.Errorf("Atomics.notify: got %s, want %s", got, want)
	}
	ok, err := vm.AwaitJobs(t.Context())
	if err != nil || !ok {
		t.Fatalf("AwaitJobs: got %t, %v, want true, nil", ok, err)
	}
	result, err := vm.Global().Get(t.Context(), "result")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), "ok"; got != want {
		t.Errorf("result: got %s, want %s", got, want)
	}
	// The resolved waiter is gone, so nothing is left to wait for.
	if ok, err := vm.AwaitJobs(t.Context()); ok || err != nil {
		t.Errorf("AwaitJobs without waiters: got %t, %v, want false, nil", ok, err)
	}
}

// TestHostFunctionRecursion checks that recursion through host functions, which runs no
// interpreter loop, throws a RangeError.
func TestHostFunctionRecursion(t *testing.T) {
	var vm ekuma.VM
	invoke := vm.FuncOf("invoke", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return args[0].Invoke(ctx, args[0])
	})
	if err := vm.Global().Set(t.Context(), "invoke", invoke); err != nil {
		t.Fatal(err)
	}
	_, err := runScript(t.Context(), &vm, "recursion", `invoke(invoke)`)
	var ex *ekuma.ScriptError
	if !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "RangeError") {
		t.Errorf("got %v, want a RangeError", err)
	}
}

// TestAtomicsWaitAsyncDroppedVM checks that a VM with a pending waiter of Atomics.waitAsync is
// collected while the data block that it waits on lives on.
func TestAtomicsWaitAsyncDroppedVM(t *testing.T) {
	var owner ekuma.VM
	sab, err := runScript(t.Context(), &owner, "sab", `new SharedArrayBuffer(4)`)
	if err != nil {
		t.Fatal(err)
	}
	blk := sab.SharedDataBlock()
	dropped := func() weak.Pointer[ekuma.VM] {
		vm := new(ekuma.VM)
		if err := vm.Global().Set(t.Context(), "sab", blk); err != nil {
			t.Fatal(err)
		}
		run(t, vm, `Atomics.waitAsync(new Int32Array(sab), 0, 0).value.then(() => {});`)
		return weak.Make(vm)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for dropped.Value() != nil {
		if time.Now().After(deadline) {
			t.Fatal("the dropped VM was not collected")
		}
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if got, want := runIn(t, sab, `String(Atomics.notify(new Int32Array(sab), 0))`), "0"; got != want {
		t.Errorf("Atomics.notify: got %s, want %s", got, want)
	}
}

func TestAwaitJobsCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		run(t, &vm, `Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0);`)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := vm.AwaitJobs(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("AwaitJobs: got %v, want %v", err, context.DeadlineExceeded)
		}
		checkUnusable(t, func() { vm.Global() })
	})
}

// TestAwaitJobsNotifiedBeforeTimeout checks that the timeout of a notified waiter does not end
// the wait for another waiter.
func TestAwaitJobsNotifiedBeforeTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		run(t, &vm, `
			var ia = new Int32Array(new SharedArrayBuffer(8));
			Atomics.waitAsync(ia, 0, 0, 1);
			Atomics.waitAsync(ia, 1, 0);
			Atomics.notify(ia, 0);
		`)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := vm.AwaitJobs(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("AwaitJobs: got %v, want %v", err, context.DeadlineExceeded)
		}
	})
}

type cancelRandSource struct {
	cancel context.CancelFunc
}

func (s *cancelRandSource) Uint64() uint64 {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	return 0
}

func TestAwaitJobsCanceledInJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		vm.SetRandomSource(&cancelRandSource{
			cancel: cancel,
		})
		run(t, &vm, `Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1)
			.value.then(() => Math.random());`)
		if ran, err := vm.AwaitJobs(ctx); !ran || !errors.Is(err, context.Canceled) {
			t.Errorf("AwaitJobs = %t, %v, want true, context.Canceled", ran, err)
		}
		checkUnusable(t, func() { vm.AwaitJobs(t.Context()) })
	})
}

func TestAwaitJobsCancellationAfterLastJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// An engine-level random source without a context-cancellation check lets the last job
		// finish without observing the cancellation.
		ekuma.SetUnobservedRandomSource(&vm, &cancelRandSource{cancel: cancel})
		run(t, &vm, `Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1)
			.value.then(() => { Math.random(); });`)
		if ran, err := vm.AwaitJobs(ctx); !ran || err != nil {
			t.Errorf("AwaitJobs = %t, %v, want true, nil", ran, err)
		}
		if ctx.Err() == nil {
			t.Error("the random source did not cancel the context")
		}
	})
}

func TestAwaitJobsWhileRunning(t *testing.T) {
	var vm ekuma.VM
	var awaitErr error
	f := vm.FuncOf("awaitJobs", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		_, awaitErr = vm.AwaitJobs(ctx)
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "awaitJobs", f); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `awaitJobs();`)
	if !errors.Is(awaitErr, ekuma.ErrRunning) {
		t.Errorf("AwaitJobs: got %v, want %v", awaitErr, ekuma.ErrRunning)
	}
	vm.Global()
}

func TestAwaitJobsCanceledBeforeFirstJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		base := time.Unix(1000, 0)
		vm.SetClock(func() time.Time { return base })
		run(t, &vm, `Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1)
			.value.then(() => { globalThis.ran = true; });`)

		cause := errors.New("canceled before first job")
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)

		var calls int
		vm.SetClock(func() time.Time {
			calls++
			if calls == 2 {
				// First call wakes AwaitJobs on the expired deadline; second call runs inside
				// expireWaiters before any job executes.
				cancel(cause)
				synctest.Wait()
			}
			return base.Add(time.Second)
		})

		ran, err := vm.AwaitJobs(ctx)
		if ran || !errors.Is(err, cause) {
			t.Errorf("AwaitJobs = %t, %v, want false, %v", ran, err, cause)
		}
		checkUnusable(t, func() { vm.Global() })
	})
}

func TestAwaitJobsRunsFinalization(t *testing.T) {
	var vm ekuma.VM
	run(t, &vm, `
globalThis.held = "pending";
globalThis.registry = new FinalizationRegistry(h => { held = h; });
registry.register({}, "cleaned");`)
	// The Go runtime queues the cleanups on its own goroutine some time after a collection.
	deadline := time.Now().Add(10 * time.Second)
	for {
		runtime.GC()
		ok, err := vm.AwaitJobs(t.Context())
		if err != nil {
			t.Fatalf("AwaitJobs: %v", err)
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("AwaitJobs: no cleanup became pending")
		}
		time.Sleep(time.Millisecond)
	}
	held, err := vm.Global().Get(t.Context(), "held")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := held.String(), "cleaned"; got != want {
		t.Errorf("held: got %s, want %s", got, want)
	}
}

func TestUnusableVMReleasesAsyncWaiters(t *testing.T) {
	var stopped, live ekuma.VM
	ctx := t.Context()
	sab, err := runScript(ctx, &stopped, "wait", `
		const ia = new Int32Array(new SharedArrayBuffer(4));
		Atomics.waitAsync(ia, 0, 0);
		ia.buffer
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}
	p, err := runScript(ctx, &live, "wait", `const ia = new Int32Array(sab); Atomics.waitAsync(ia, 0, 0).value`)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := stopped.AwaitJobs(canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("AwaitJobs: got %v, want context.Canceled", err)
	}
	checkUnusable(t, func() { stopped.AwaitJobs(ctx) })
	run(t, &live, `Atomics.notify(ia, 0, 1)`)
	if state, result := p.PromiseState(); state != ekuma.PromiseFulfilled || result.String() != "ok" {
		t.Errorf("live waiter = %v, %v, want fulfilled, ok", state, result)
	}
	runtime.KeepAlive(&stopped)
}

func TestWaitAsyncNotifyDuringMicrotasks(t *testing.T) {
	skipAgents(t)
	ctx := t.Context()
	var a, b ekuma.VM
	sab, err := runScript(ctx, &a, "setup", `
		const sab = new SharedArrayBuffer(16);
		const ia = new Int32Array(sab);
		sab
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}
	if err := a.Global().Set(ctx, "notifyB", a.FuncOf("notifyB", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		v, err := runScript(ctx, &b, "notify", `Atomics.notify(new Int32Array(sab), 0)`)
		return v.Float(), err
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(ctx, &a, "starve", `
		var done = false;
		var steps = 0;
		Atomics.waitAsync(ia, 0, 0).value.then(v => { done = v; });
		(async function() {
			while (!done && steps < 50000) {
				await null;
				steps++;
				if (steps === 100) {
					notifyB();
				}
			}
		})();
	`); err != nil {
		t.Fatal(err)
	}
	done, err := a.Global().Get(ctx, "done")
	if err != nil {
		t.Fatal(err)
	}
	if done.String() != "ok" {
		t.Errorf("done = %q, want %q", done.String(), "ok")
	}
	steps, err := a.Global().Get(ctx, "steps")
	if err != nil {
		t.Fatal(err)
	}
	if steps.Float() >= 50000 {
		t.Errorf("steps = %v, want < 50000", steps.Float())
	}
}

func TestWaitAsyncClockPanic(t *testing.T) {
	skipAgents(t)
	ctx := t.Context()
	var a, b ekuma.VM
	sab, err := runScript(ctx, &a, "setup", `
		const sab = new SharedArrayBuffer(16);
		const ia = new Int32Array(sab);
		var res = [];
		sab
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}

	panicOnce := true
	a.SetClock(func() time.Time {
		if panicOnce {
			panicOnce = false
			panic("clock")
		}
		return time.Now()
	})
	var panicked bool
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_, _ = runScript(ctx, &a, "wait-panic", `Atomics.waitAsync(ia, 0, 0, 5).value.then(v => res.push("phantom " + v))`)
	}()
	if !panicked {
		t.Fatal("waitAsync with panicking clock did not panic")
	}
	checkUnusable(t, func() { a.SetClock(nil) })
	if got := run(t, &b, `Atomics.notify(new Int32Array(sab), 0)`); got != "0" {
		t.Errorf("remaining waiters = %s, want 0", got)
	}
}

func TestAtomicsTimeoutRounding(t *testing.T) {
	for _, tc := range []struct {
		ms string
		ns int64
	}{
		{
			ms: "0.1",
			ns: 100001,
		},
		{
			// The binary64 fraction is 373/512 ms, or 728515.625 ns.
			ms: "9223372036853.729",
			ns: 9223372036853728516,
		},
	} {
		t.Run("async/"+tc.ms, func(t *testing.T) {
			var vm ekuma.VM
			var ns int64
			vm.SetClock(func() time.Time { return time.Unix(0, ns) })
			p, err := runScript(t.Context(), &vm, "wait", `
				const ia = new Int32Array(new SharedArrayBuffer(4));
				Atomics.waitAsync(ia, 0, 0, `+tc.ms+`).value`)
			if err != nil {
				t.Fatal(err)
			}
			ns = tc.ns - 1
			run(t, &vm, "0")
			if state, _ := p.PromiseState(); state != ekuma.PromisePending {
				t.Errorf("state at %d ns = %v, want pending", ns, state)
			}
			ns++
			run(t, &vm, "0")
			if state, v := p.PromiseState(); state != ekuma.PromiseFulfilled || v.String() != "timed-out" {
				t.Errorf("state at %d ns = %v, %v, want fulfilled with timed-out", ns, state, v)
			}
		})
		t.Run("sync/"+tc.ms, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				vm.SetCanBlock(true)
				var reads int
				vm.SetClock(func() time.Time {
					reads++
					switch reads {
					case 1:
						return time.Unix(0, 0)
					case 2:
						return time.Unix(0, tc.ns-1)
					default:
						return time.Unix(0, tc.ns)
					}
				})
				got := run(t, &vm, `Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, `+tc.ms+`)`)
				if got != "timed-out" || reads < 3 {
					t.Errorf("wait returned %q after %d clock reads, want timeout at %d ns", got, reads, tc.ns)
				}
			})
		})
	}
}

func TestFrozenClockWait(t *testing.T) {
	skipAgents(t)
	ctx := t.Context()
	base := time.Unix(1000, 0)

	t.Run("AwaitJobs", func(t *testing.T) {
		var vm ekuma.VM
		var calls int
		vm.SetClock(func() time.Time {
			calls++
			return base
		})
		if _, err := runScript(ctx, &vm, "wait", `
			const ia = new Int32Array(new SharedArrayBuffer(16));
			Atomics.waitAsync(ia, 0, 0, 0.001);
		`); err != nil {
			t.Fatal(err)
		}
		calls = 0
		waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		_, _ = vm.AwaitJobs(waitCtx)
		cancel()
		if calls > 500 {
			t.Errorf("clock calls = %d, want <= 500", calls)
		}
	})

	t.Run("AtomicsWait", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetCanBlock(true)
		var calls int
		vm.SetClock(func() time.Time {
			calls++
			return base
		})
		waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		_, _ = runScript(waitCtx, &vm, "wait", `
			const ia = new Int32Array(new SharedArrayBuffer(16));
			Atomics.wait(ia, 0, 0, 0.001);
		`)
		cancel()
		if calls > 500 {
			t.Errorf("clock calls = %d, want <= 500", calls)
		}
	})
}

func TestWaitAsyncNotifyBeforeTimeoutOrder(t *testing.T) {
	skipAgents(t)
	ctx := t.Context()
	var a, b ekuma.VM
	sab, err := runScript(ctx, &a, "setup", `
		const sab = new SharedArrayBuffer(16);
		const ia = new Int32Array(sab);
		var order = [];
		sab
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}
	if err := a.Global().Set(ctx, "sleepMs", a.FuncOf("sleepMs", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		time.Sleep(time.Duration(args[0].Float()) * time.Millisecond)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := a.Global().Set(ctx, "notifyB", a.FuncOf("notifyB", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		v, err := runScript(ctx, &b, "notify", `Atomics.notify(new Int32Array(sab), 0)`)
		return v.Float(), err
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(ctx, &a, "order", `
		Atomics.waitAsync(ia, 0, 0, 50).value.then(v => order.push("w1:" + v));
		Atomics.waitAsync(ia, 1, 0, 15).value.then(v => order.push("w2:" + v));
		Promise.resolve().then(() => order.push("job"));
		sleepMs(5);
		notifyB();
		sleepMs(30);
	`); err != nil {
		t.Fatal(err)
	}
	got, err := runScript(ctx, &a, "check", `order.join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "job,w1:ok,w2:timed-out" {
		t.Errorf("order = %q, want %q", got.String(), "job,w1:ok,w2:timed-out")
	}
}

func TestSharedArrayBufferGrownByAnotherVM(t *testing.T) {
	skipAgents(t)
	var vm ekuma.VM
	sab, err := runScript(t.Context(), &vm, "grow", `
const sab = new SharedArrayBuffer(4, {maxByteLength: 16});
globalThis.ta = new Int32Array(sab);
sab`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := runIn(t, sab, `sab.grow(12); new Int32Array(sab)[2] = 7; String(sab.byteLength)`), "12"; got != want {
		t.Errorf("byteLength in the other VM: got %s, want %s", got, want)
	}
	if got, want := run(t, &vm, `[ta.buffer.byteLength, ta.length, ta[2]].join()`), "12,3,7"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAtomicsAcrossVMs(t *testing.T) {
	skipAgents(t)
	const (
		agents = 4
		n      = 2000
	)
	var vm ekuma.VM
	sab, err := runScript(t.Context(), &vm, "main", `globalThis.ta = new Int32Array(new SharedArrayBuffer(4 * (2 + 4))); ta.buffer`)
	if err != nil {
		t.Fatal(err)
	}
	// Each agent counts with Atomics.add and with a compareExchange loop, and writes its own
	// element without atomics.
	src := `
const ta = new Int32Array(sab);
for (let i = 0; i < ` + strconv.Itoa(n) + `; i++) {
	Atomics.add(ta, 0, 1);
	for (;;) {
		const old = Atomics.load(ta, 1);
		if (Atomics.compareExchange(ta, 1, old, old + 1) === old) {
			break;
		}
	}
	ta[2 + id] = i;
}`
	blk := sab.SharedDataBlock()
	var wg sync.WaitGroup
	errs := make([]error, agents)
	for id := range agents {
		wg.Go(func() {
			var avm ekuma.VM
			if err := avm.Global().Set(t.Context(), "sab", blk); err != nil {
				errs[id] = err
				return
			}
			if err := avm.Global().Set(t.Context(), "id", id); err != nil {
				errs[id] = err
				return
			}
			_, errs[id] = runScript(context.Background(), &avm, "agent", src)
		})
	}
	wg.Wait()
	for id, err := range errs {
		if err != nil {
			t.Fatalf("agent %d: %v", id, err)
		}
	}
	want := strconv.Itoa(agents*n) + "," + strconv.Itoa(agents*n)
	for range agents {
		want += "," + strconv.Itoa(n-1)
	}
	if got := run(t, &vm, `[...ta].join()`); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// zoneType is a local time type of a time zone.
type zoneType struct {
	// offset is the offset from UTC in seconds.
	offset int32
	abbr   string
}

// daylightSavingZone returns a time zone that is std except from start until end, two instants
// in Unix seconds, when it is dst. The data is built here so that the test does not depend on
// the time zone database of the machine.
func daylightSavingZone(t *testing.T, std, dst zoneType, start, end uint32) *time.Location {
	t.Helper()
	return namedDaylightSavingZone(t, "Test/"+std.abbr, std, dst, start, end)
}

// namedDaylightSavingZone is [daylightSavingZone] with the name name.
func namedDaylightSavingZone(t *testing.T, name string, std, dst zoneType, start, end uint32) *time.Location {
	t.Helper()
	be := binary.BigEndian
	var b []byte
	b = append(b, "TZif"...)
	b = append(b, make([]byte, 16)...)
	// The counts of UT indicators, standard indicators, leap seconds, transitions, types and abbreviation bytes.
	for _, n := range []uint32{0, 0, 0, 2, 2, uint32(len(std.abbr) + len(dst.abbr) + 2)} {
		b = be.AppendUint32(b, n)
	}
	b = be.AppendUint32(b, start)
	b = be.AppendUint32(b, end)
	b = append(b, 1, 0)
	b = be.AppendUint32(b, uint32(std.offset))
	b = append(b, 0, 0)
	b = be.AppendUint32(b, uint32(dst.offset))
	b = append(b, 1, byte(len(std.abbr)+1))
	b = append(b, std.abbr+"\x00"+dst.abbr+"\x00"...)
	loc, err := time.LoadLocationFromTZData(name, b)
	if err != nil {
		t.Fatalf("LoadLocationFromTZData: %v", err)
	}
	return loc
}

// offsetLocation builds a named TZif zone with one offset per period, including
// the period before the first transition. All times and offsets are in seconds.
func offsetLocation(t *testing.T, transitions []int64, offsets ...int32) *time.Location {
	t.Helper()
	return locationWithFooter(t, "", transitions, offsets...)
}

func locationWithFooter(t *testing.T, footer string, transitions []int64, offsets ...int32) *time.Location {
	t.Helper()
	return locationWithVersionedFooter(t, '2', footer, transitions, offsets...)
}

func locationWithVersionedFooter(t *testing.T, version byte, footer string, transitions []int64, offsets ...int32) *time.Location {
	t.Helper()
	be := binary.BigEndian
	var b []byte
	// TZif v2/v3 has a legacy block followed by one with 64-bit transition times.
	for _, n := range []int{0, len(transitions)} {
		b = append(b, 'T', 'Z', 'i', 'f', version)
		b = append(b, make([]byte, 15+3*4)...)
		b = be.AppendUint32(b, uint32(n))
		b = be.AppendUint32(b, uint32(n+1))
		b = be.AppendUint32(b, 4)
		for _, sec := range transitions[:n] {
			b = be.AppendUint64(b, uint64(sec))
		}
		for i := range n {
			b = append(b, byte(i+1))
		}
		for _, off := range offsets[:n+1] {
			b = be.AppendUint32(b, uint32(off))
			b = append(b, 0, 0)
		}
		b = append(b, "LMT\x00"...)
	}
	b = append(b, "\n"+footer+"\n"...)
	loc, err := time.LoadLocationFromTZData("Europe/Berlin", b)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestNearbyTimeZoneTransitions(t *testing.T) {
	const hour = 3600
	for _, tc := range []struct {
		name    string
		last    int32
		gapHour int
		want    string
	}{
		{
			name:    "canceling",
			last:    hour,
			gapHour: 2,
			want:    "0.5,1.5,1.5,1.5,6,12.5",
		},
		{
			name:    "cumulative",
			last:    3 * hour,
			gapHour: 15,
			want:    "12.5,13.5,13.5,13.5,6,12.5",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(offsetLocation(t, []int64{hour, 13 * hour}, hour, 2*hour, tc.last))
			vm.SetClock(func() time.Time { return time.Unix(6*hour, 0) })
			// 08:00 uses the middle offset. 14:30 repeats when the second change goes back.
			got := run(t, &vm, `
				const z = Temporal.Now.zonedDateTimeISO();
				const hour = `+strconv.Itoa(tc.gapHour)+`;
				const gap = ["earlier", "later", "compatible"].map(disambiguation =>
					z.with({hour, minute: 30}, {disambiguation}).epochMilliseconds);
				[...gap, new Date(1970, 0, 1, hour, 30), new Date(1970, 0, 1, 8),
					new Date(1970, 0, 1, 14, 30)].map(t => t / 3600000).join()
			`)
			if got != tc.want {
				t.Errorf("UTC hours = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestChainedTimeZoneGaps(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(offsetLocation(t, []int64{3600, 4500}, 0, 3600, 7200))
	vm.SetClock(func() time.Time { return time.Unix(0, 0) })
	got := run(t, &vm, `
		const z = Temporal.Now.zonedDateTimeISO();
		[1, 2].flatMap(hour => {
			const fields = {hour, minute: 30, nanosecond: 123};
			return ["earlier", "later", "compatible", "reject"].map(disambiguation => {
				try {
					return z.with(fields, {disambiguation}).epochNanoseconds;
				} catch (e) {
					if (e instanceof RangeError) return "range";
					throw e;
				}
			});
		}).join()
	`)
	const gap = "1800000000123,5400000000123,5400000000123,range"
	if want := gap + "," + gap; got != want {
		t.Errorf("epoch nanoseconds = %s, want %s", got, want)
	}
}

func TestFooterTimeZoneTransitions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		footer     string
		transition time.Time
	}{
		{
			name:       "year boundary",
			footer:     "<+05>-5<+06>,J1/2,J200/2",
			transition: time.Date(2041, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "before epoch",
			footer:     "STD0DST,J2/2,J200/2",
			transition: time.Date(1969, 1, 3, 2, 0, 0, 0, time.UTC),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(locationWithFooter(t, tc.footer, nil, 0))
			vm.SetClock(func() time.Time { return tc.transition })
			got := run(t, &vm, `
				const z = Temporal.Now.zonedDateTimeISO();
				const next = z.subtract({hours: 1}).getTimeZoneTransition("next");
				const prev = z.add({hours: 22, seconds: 1}).getTimeZoneTransition("previous");
				[next.epochMilliseconds - Date.now(), prev.epochMilliseconds - Date.now(),
					z.offsetNanoseconds !== z.subtract({seconds: 1}).offsetNanoseconds].join()
			`)
			if got != "0,0,true" {
				t.Errorf("next, previous and offset change = %s, want 0,0,true", got)
			}
		})
	}
}

func TestFooterTimeZoneTransitionSymmetry(t *testing.T) {
	loc := locationWithFooter(t, "EST5EDT,M3.2.0,M11.1.0", nil, 0)
	for _, tc := range []struct {
		name string
		from time.Time
	}{
		{
			name: "pre-1970 leap year 1968",
			from: time.Date(1967, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "post-table leap year 2040",
			from: time.Date(2039, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(loc)
			vm.SetClock(func() time.Time { return tc.from })
			got := run(t, &vm, `
				const from = Temporal.Now.zonedDateTimeISO();
				const to = from.add({years: 4});
				const fwd = [];
				for (let cur = from; ;) {
					const tr = cur.getTimeZoneTransition("next");
					if (!tr || tr.epochNanoseconds >= to.epochNanoseconds) break;
					fwd.push(tr.epochMilliseconds);
					cur = tr;
				}
				const bwd = [];
				for (let cur = to; ;) {
					const tr = cur.getTimeZoneTransition("previous");
					if (!tr || tr.epochNanoseconds <= from.epochNanoseconds) break;
					bwd.push(tr.epochMilliseconds);
					cur = tr;
				}
				bwd.reverse();
				[fwd.length > 0, fwd.join(",") === bwd.join(",")].join()
			`)
			if got != "true,true" {
				t.Errorf("forward/backward transition symmetry = %s, want true,true", got)
			}
		})
	}
}

func TestYearSpanningFooterTimeZone(t *testing.T) {
	t.Run("negative offset EST5EDT", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetTimeZone(locationWithVersionedFooter(t, '3', "EST5EDT,0/0,J365/25", nil, 0))
		vm.SetClock(func() time.Time { return time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC) })
		got := run(t, &vm, `
			const tz = Temporal.Now.zonedDateTimeISO();
			const disambiguate = (fields) => ["compatible", "earlier", "later", "reject"].map(disambiguation => {
				try {
					return Temporal.ZonedDateTime.from({ timeZone: tz, ...fields }, { disambiguation }).toInstant().toString();
				} catch (e) {
					if (e instanceof RangeError) return "range";
					throw e;
				}
			}).join(",");

			const gap = disambiguate({ year: 2026, month: 1, day: 1, hour: 0, minute: 30 });
			const fold = disambiguate({ year: 2025, month: 12, day: 31, hour: 19, minute: 30 });
			const startOfDay = Temporal.ZonedDateTime.from({ timeZone: tz, year: 2026, month: 1, day: 1, hour: 12 })
				.startOfDay().toInstant().toString();
			const tr1 = tz.getTimeZoneTransition("next");
			const tr2 = tr1.getTimeZoneTransition("next");
			const prev = tr2.add({ hours: 1 }).getTimeZoneTransition("previous");
			const pre1970 = Temporal.Instant.from("1969-12-31T12:00:00Z").toZonedDateTimeISO(tz);
			const tr1970a = pre1970.getTimeZoneTransition("next");
			const tr1970b = tr1970a.getTimeZoneTransition("next");
			const legacyDate = new Date(2025, 11, 31, 19, 30).toISOString();

			[
				gap,
				fold,
				startOfDay,
				tr1.toInstant().toString(),
				tr2.toInstant().toString(),
				prev.toInstant().toString(),
				tr1970a.toInstant().toString(),
				tr1970b.toInstant().toString(),
				legacyDate,
			].join("\n")
		`)
		want := strings.Join([]string{
			"2026-01-01T05:30:00Z,2026-01-01T04:30:00Z,2026-01-01T05:30:00Z,range",
			"2025-12-31T23:30:00Z,2025-12-31T23:30:00Z,2026-01-01T00:30:00Z,range",
			"2026-01-01T05:00:00Z",
			"2026-01-01T00:00:00Z",
			"2026-01-01T05:00:00Z",
			"2026-01-01T05:00:00Z",
			"1970-01-01T00:00:00Z",
			"1970-01-01T05:00:00Z",
			"2025-12-31T23:30:00.000Z",
		}, "\n")
		if got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("positive offset +14/+15", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetTimeZone(locationWithVersionedFooter(t, '3', "<+14>-14<+15>,0/0,J365/25", nil, 0))
		vm.SetClock(func() time.Time { return time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC) })
		got := run(t, &vm, `
			const tz = Temporal.Now.zonedDateTimeISO();
			const tr1 = tz.getTimeZoneTransition("previous");
			const tr2 = tr1.getTimeZoneTransition("previous");
			[tr1.toInstant().toString(), tr2.toInstant().toString()].join(",")
		`)
		const want = "2025-01-01T00:00:00Z,2024-12-31T10:00:00Z"
		if got != want {
			t.Errorf("previous transitions = %s, want %s", got, want)
		}
	})
}

func TestDateSubMinuteNegativeOffset(t *testing.T) {
	at := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		loc        *time.Location
		wantOffset string
	}{
		{
			name:       "Africa/Accra +0s",
			loc:        time.FixedZone("Africa/Accra", 0),
			wantOffset: "GMT+0000",
		},
		{
			name:       "Africa/Accra +52s",
			loc:        time.FixedZone("Africa/Accra", 52),
			wantOffset: "GMT+0000",
		},
		{
			name:       "Africa/Accra -52s",
			loc:        time.FixedZone("Africa/Accra", -52),
			wantOffset: "GMT-0000",
		},
		{
			name:       "Africa/Accra -1s",
			loc:        time.FixedZone("Africa/Accra", -1),
			wantOffset: "GMT-0000",
		},
		{
			name:       "Africa/Accra -59s",
			loc:        time.FixedZone("Africa/Accra", -59),
			wantOffset: "GMT-0000",
		},
		{
			name:       "Africa/Accra -60s",
			loc:        time.FixedZone("Africa/Accra", -60),
			wantOffset: "GMT-0001",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(tc.loc)
			vm.SetClock(func() time.Time { return at })
			got := run(t, &vm, `
				const d = new Date(Date.UTC(1900, 0, 1));
				[Date(), d.toString(), d.toTimeString()].join(" | ")
			`)
			for part := range strings.SplitSeq(got, " | ") {
				if !strings.Contains(part, tc.wantOffset) {
					t.Errorf("Date formatting = %q, want %s", got, tc.wantOffset)
					break
				}
			}
		})
	}
}

func TestSkippedMidnightAfterTransition(t *testing.T) {
	const hour = 3600
	var vm ekuma.VM
	// The second transition skips midnight on January 2, fourteen hours after the first.
	vm.SetTimeZone(offsetLocation(t, []int64{15 * hour, 29 * hour}, -4*hour, -5*hour, -4*hour))
	vm.SetClock(func() time.Time { return time.Unix(36*hour, 0) })
	got := run(t, &vm, `
		const z = Temporal.Now.zonedDateTimeISO();
		[z.startOfDay().epochMilliseconds / 3600000, z.hoursInDay].join()
	`)
	if got != "29,23" {
		t.Errorf("start hour and hours in day = %s, want 29,23", got)
	}
}

func TestZonedDateTimeRoundDayBeforeStartOfDay(t *testing.T) {
	const hour = 3600
	var vm ekuma.VM
	// At 22:00Z on 1970-01-01, offset jumps from +00:00 to +03:00 (local 1970-01-02T01:00:00),
	// then at 23:00Z falls back to +00:00 (local 1970-01-01T23:00:00). StartOfDay(1970-01-02)
	// is 24:00Z, so 22:30Z has local date 1970-01-02 while its instant is before StartOfDay.
	vm.SetTimeZone(offsetLocation(t, []int64{22 * hour, 23 * hour}, 0, 3*hour, 0))
	vm.SetClock(func() time.Time { return time.Unix(22*hour+1800, 0) })
	got := run(t, &vm, `
		const z = Temporal.Now.zonedDateTimeISO();
		const start = z.startOfDay().epochNanoseconds;
		const modes = [
			"ceil", "floor", "expand", "trunc",
			"halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven",
		];
		const bad = modes.filter(roundingMode =>
			z.round({ smallestUnit: "day", roundingMode }).epochNanoseconds !== start
		);
		[z.toPlainDate().toString(), z.epochNanoseconds < start, bad.join(",")].join("|")
	`)
	if want := "1970-01-02|true|"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestZonedDateTimeDifferenceAcrossLargeForwardJump(t *testing.T) {
	const (
		hour   = 3600
		minute = 60
	)
	tests := []struct {
		name       string
		transition int64
		beforeOff  int32
		afterOff   int32
		z1Sec      int64
		want       string
	}{
		{
			name:       "+25h jump",
			transition: 12 * hour,
			beforeOff:  -12 * hour,
			afterOff:   13 * hour,
			z1Sec:      13 * hour,
			want:       "PT1H,-PT1H,-PT1H,PT1H,PT1H,-PT1H",
		},
		{
			name:       "+47h jump",
			transition: 23 * hour,
			beforeOff:  -(23*hour + 30*minute),
			afterOff:   23*hour + 30*minute,
			z1Sec:      24 * hour,
			// Stepping back 2 calendar days across a +47h jump spans exactly 1 hour,
			// so rounding -40m with halfExpand to 1h carries into -P2D.
			want: "PT1H,-P2D,-PT1H,P2D,PT1H,-P2D",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(offsetLocation(t, []int64{tc.transition}, tc.beforeOff, tc.afterOff))
			vm.SetClock(func() time.Time { return time.Unix(tc.z1Sec, 0) })
			got := run(t, &vm, `
				const z1 = Temporal.Now.zonedDateTimeISO();
				const z2 = z1.add({ minutes: 40 });
				const opts = { largestUnit: "day", smallestUnit: "hour", roundingMode: "halfExpand" };
				[
					z1.until(z2, opts).toString(),
					z2.until(z1, opts).toString(),
					z1.since(z2, opts).toString(),
					z2.since(z1, opts).toString(),
					Temporal.Duration.from({ minutes: 40 }).round({ ...opts, relativeTo: z1 }).toString(),
					Temporal.Duration.from({ minutes: -40 }).round({ ...opts, relativeTo: z2 }).toString(),
				].join(",")
			`)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTimeZoneGapAtEpochLimits(t *testing.T) {
	const limit = 8640000000000
	for _, tc := range []struct {
		name       string
		transition int64
		before     int32
	}{
		{
			name:       "minimum",
			transition: -limit + 3600,
			before:     -3600,
		},
		{
			name:       "maximum",
			transition: limit - 3600,
			before:     3600,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(offsetLocation(t, []int64{tc.transition}, tc.before, tc.before+3600))
			vm.SetClock(func() time.Time { return time.Unix(tc.transition, 0) })
			got := run(t, &vm, `
				const z = Temporal.Now.zonedDateTimeISO();
				const gap = z.with({hour: 0, minute: 30});
				[z.startOfDay().epochMilliseconds - Date.now(), gap.epochMilliseconds - Date.now()].join()
			`)
			if got != "0,1800000" {
				t.Errorf("milliseconds from transition = %s, want 0,1800000", got)
			}
		})
	}
}

func TestSkippedMidnightBeforeEpochLimit(t *testing.T) {
	const minSec = -8640000000000
	var vm ekuma.VM
	vm.SetTimeZone(offsetLocation(t, []int64{minSec - 3600}, 3600, 7200))
	vm.SetClock(func() time.Time { return time.Unix(minSec, 0) })
	got := run(t, &vm, `
		const z = Temporal.Now.zonedDateTimeISO();
		try { z.startOfDay(); } catch (e) { e instanceof RangeError; }
	`)
	if got != "true" {
		t.Errorf("startOfDay at an out-of-range transition: got %s, want a RangeError", got)
	}
}

// TestDateOffsetTransitions checks local times at the transitions of time zones:
// a skipped local time takes the offset before the transition, a repeated one is the
// earlier instant, and the offset stays defined at the limits of the time values.
func TestDateOffsetTransitions(t *testing.T) {
	var vm ekuma.VM
	// Central Europe in 2021.
	centralEurope := daylightSavingZone(t, zoneType{offset: 1 * 3600, abbr: "CET"}, zoneType{offset: 2 * 3600, abbr: "CEST"},
		1616893200, // 2021-03-28T01:00:00Z
		1635642000, // 2021-10-31T01:00:00Z
	)
	// Lord Howe Island from 2020 to 2021, whose daylight saving time shifts by 30 minutes.
	lordHowe := daylightSavingZone(t, zoneType{offset: 10*3600 + 30*60, abbr: "+1030"}, zoneType{offset: 11 * 3600, abbr: "+11"},
		1601739000, // 2020-10-03T15:30:00Z
		1617462000, // 2021-04-03T15:00:00Z
	)
	// Cuba in 2021, whose transitions are at local midnight.
	cuba := daylightSavingZone(t, zoneType{offset: -5 * 3600, abbr: "CST"}, zoneType{offset: -4 * 3600, abbr: "CDT"},
		1615698000, // 2021-03-14T05:00:00Z
		1636261200, // 2021-11-07T05:00:00Z
	)
	tests := []struct {
		zone *time.Location
		src  string
		want string
	}{
		{
			zone: centralEurope,
			src:  `new Date(2021, 2, 28, 2, 30).toISOString()`,
			want: "2021-03-28T01:30:00.000Z",
		},
		{
			zone: centralEurope,
			src:  `new Date("2021-03-28T02:30").getHours()`,
			want: "3",
		},
		{
			zone: centralEurope,
			src:  `new Date(2021, 9, 31, 2, 30).toISOString()`,
			want: "2021-10-31T00:30:00.000Z",
		},
		{
			zone: centralEurope,
			src:  `new Date(Date.UTC(2021, 9, 31, 1, 30)).toString()`,
			want: "Sun Oct 31 2021 02:30:00 GMT+0100 (CET)",
		},
		{
			zone: centralEurope,
			src:  `var d = new Date(Date.UTC(2021, 9, 31, 1, 30)); Date.parse(d.toString()) === d.getTime()`,
			want: "true",
		},
		{
			zone: centralEurope,
			src:  `[new Date(-8.64e15).getTimezoneOffset(), new Date(8.64e15).getTimezoneOffset()].join()`,
			want: "-60,-60",
		},
		{
			zone: lordHowe,
			src:  `new Date(2020, 9, 4, 2, 15).toISOString()`,
			want: "2020-10-03T15:45:00.000Z",
		},
		{
			zone: lordHowe,
			src:  `new Date(2021, 3, 4, 1, 45).toISOString()`,
			want: "2021-04-03T14:45:00.000Z",
		},
		{
			zone: cuba,
			src:  `new Date(2021, 2, 14).toISOString()`,
			want: "2021-03-14T05:00:00.000Z",
		},
		{
			zone: cuba,
			src:  `new Date(2021, 10, 7).toISOString()`,
			want: "2021-11-07T04:00:00.000Z",
		},
	}
	for _, tc := range tests {
		vm.SetTimeZone(tc.zone)
		v, err := runScript(t.Context(), &vm, "date", tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.src, err)
			continue
		}
		if got := toString(t, &vm, v); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.src, got, tc.want)
		}
	}
}

// TestTemporalTimeZone checks that Temporal and Intl take a system time zone whose name the
// platform does not know from VM.SetTimeZone as the offset time zone of its current offset,
// which Date agrees with, and that the name is not a time zone identifier.
func TestTemporalTimeZone(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(daylightSavingZone(t, zoneType{offset: 1 * 3600, abbr: "CET"}, zoneType{offset: 2 * 3600, abbr: "CEST"},
		1616893200, // 2021-03-28T01:00:00Z
		1635642000, // 2021-10-31T01:00:00Z
	))
	const src = `[
		Temporal.Now.timeZoneId(),
		Temporal.Now.zonedDateTimeISO().offset,
		new Date().getTimezoneOffset(),
		new Intl.DateTimeFormat("en", { timeZoneName: "longOffset" }).formatToParts().find(p => p.type === "timeZoneName").value,
		(() => { try { Temporal.ZonedDateTime.from("2021-06-01T12:00[Test/CET]"); } catch (e) { return e instanceof RangeError; } })(),
	].join()`
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{
			now:  time.Date(2021, 6, 1, 0, 0, 0, 0, time.UTC),
			want: "+02:00,+02:00,-120,GMT+02:00,true",
		},
		{
			now:  time.Date(2021, 12, 1, 0, 0, 0, 0, time.UTC),
			want: "+01:00,+01:00,-60,GMT+01:00,true",
		},
	} {
		vm.SetClock(func() time.Time { return tc.now })
		v, err := runScript(t.Context(), &vm, "temporal", src)
		if err != nil {
			t.Errorf("%v: %v", tc.now, err)
			continue
		}
		if got := toString(t, &vm, v); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.now, got, tc.want)
		}
	}
}

func TestTemporalZonedFallbackNudge(t *testing.T) {
	if _, err := time.LoadLocation("America/New_York"); err != nil {
		t.Skipf("no time zone database: %v", err)
	}
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "until",
			src: `
				const zdt1 = Temporal.ZonedDateTime.from("2020-11-01T01:30:00-05:00[America/New_York]");
				const zdt2 = Temporal.ZonedDateTime.from("2020-11-02T01:29:00-05:00[America/New_York]");
				zdt1.until(zdt2, { largestUnit: "day", smallestUnit: "hour", roundingMode: "halfExpand" }).toString();
			`,
			want: "P1D",
		},
		{
			name: "since",
			src: `
				const zdt1 = Temporal.ZonedDateTime.from("2020-11-01T01:30:00-05:00[America/New_York]");
				const zdt2 = Temporal.ZonedDateTime.from("2020-10-31T01:31:00-04:00[America/New_York]");
				zdt1.since(zdt2, { largestUnit: "day", smallestUnit: "hour", roundingMode: "halfExpand" }).toString();
			`,
			want: "P1D",
		},
		{
			name: "duration round",
			src: `
				const d = Temporal.Duration.from({ hours: 23, minutes: 59 });
				d.round({
					relativeTo: "2020-11-01T01:30:00-05:00[America/New_York]",
					largestUnit: "day",
					smallestUnit: "hour",
					roundingMode: "halfExpand",
				}).toString();
			`,
			want: "P1D",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			v, err := runScript(t.Context(), &vm, tc.name, tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := toString(t, &vm, v); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTemporalZonedRoundNonPositiveDayLength(t *testing.T) {
	const hour = 3600
	tests := []struct {
		name string
		loc  *time.Location
		now  time.Time
	}{
		{
			// Transition at t=12h jumps 25h forward (-12h -> +13h), skipping both 1970-01-01T00:00
			// and 1970-01-02T00:00. Transition at t=13h jumps back to -11h (1970-01-01T02:00) so
			// dt.Date is 1970-01-01, and transition at t=14h jumps back to +13h (1970-01-02T03:00)
			// so 1970-01-02T00:00 never occurs and both StartOfDay calls resolve to t=12h.
			name: "zero day length",
			loc:  offsetLocation(t, []int64{12 * hour, 13 * hour, 14 * hour}, -12*hour, 13*hour, -11*hour, 13*hour),
			now:  time.Unix(13*hour, 0).UTC(),
		},
		{
			// Transition at t=0 jumps -12h -> +13h (skipping 1970-01-01T00:00); 1970-01-02T00:00
			// occurs at t=39600 (11h). Transition at t=39601 jumps +13h -> -12h so 1970-01-01T00:00
			// occurs later at t=43200 (12h), giving StartOfDay(1970-01-02) < StartOfDay(1970-01-01).
			name: "negative day length",
			loc:  offsetLocation(t, []int64{0, 11*hour + 1}, -12*hour, 13*hour, -12*hour),
			now:  time.Unix(13*hour, 0).UTC(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(tc.loc)
			vm.SetClock(func() time.Time { return tc.now })
			_, err := runScript(t.Context(), &vm, "round", `Temporal.Now.zonedDateTimeISO().round({ smallestUnit: "day" })`)
			if _, ok := errors.AsType[*ekuma.ScriptError](err); !ok {
				t.Fatalf("got error %v, want *ScriptError", err)
			}
			v, err := runScript(t.Context(), &vm, "check", `(() => { try { Temporal.Now.zonedDateTimeISO().round({ smallestUnit: "day" }); return false; } catch (e) { return e instanceof RangeError; } })()`)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := toString(t, &vm, v); got != "true" {
				t.Errorf("got %q, want %q", got, "true")
			}
		})
	}
}

func TestTemporalDurationNudgeNonPositiveUnit(t *testing.T) {
	const hour = 3600
	tests := []struct {
		name string
		loc  *time.Location
		now  time.Time
		dur  string
	}{
		{
			// 24h forward jump at t=12h (-12h -> +12h) skips 1970-01-01 completely.
			// At t=24h (1970-01-02T12:00+12:00), -1 day (1970-01-01T12:00) disambiguates to 1970-01-02T12:00+12:00.
			name: "zero-length skipped day",
			loc:  offsetLocation(t, []int64{12 * hour}, -12*hour, 12*hour),
			now:  time.Unix(24*hour, 0).UTC(),
			dur:  `{ hours: -1 }`,
		},
		{
			// At t=0, offset jumps -12h -> +13h so 1970-01-02T00:00 occurs at t=11h.
			// At t=11h+1, offset drops back to -12h so 1970-01-01T00:00 occurs at t=12h > t=11h (inverted day).
			name: "inverted day window",
			loc:  offsetLocation(t, []int64{0, 11*hour + 1}, -12*hour, 13*hour, -12*hour),
			now:  time.Unix(12*hour, 0).UTC(),
			dur:  `{ hours: 1 }`,
		},
		{
			name: "inverted day window with zero duration",
			loc:  offsetLocation(t, []int64{0, 11*hour + 1}, -12*hour, 13*hour, -12*hour),
			now:  time.Unix(12*hour, 0).UTC(),
			dur:  `"PT0S"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetTimeZone(tc.loc)
			vm.SetClock(func() time.Time { return tc.now })
			src := `(() => {
				const rel = Temporal.Now.zonedDateTimeISO();
				const d = Temporal.Duration.from(` + tc.dur + `);
				const throwsRange = (fn) => {
					try { fn(); return false; } catch (e) { return e instanceof RangeError; }
				};
				return [
					throwsRange(() => d.total({ unit: "day", relativeTo: rel })),
					throwsRange(() => d.round({ smallestUnit: "day", relativeTo: rel })),
					throwsRange(() => d.round({ smallestUnit: "day", relativeTo: rel, roundingMode: "trunc" })),
				].join(",");
			})()`
			v, err := runScript(t.Context(), &vm, "check", src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := toString(t, &vm, v); got != "true,true,true" {
				t.Errorf("got %q, want %q", got, "true,true,true")
			}
		})
	}
}

// TestShadowRealmCancel checks that an interruption in a ShadowRealm bypasses
// JavaScript exception handlers and makes the VM unusable.
func TestShadowRealmCancel(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "evaluate",
			src:  `r.evaluate("for (;;) {}")`,
		},
		{
			name: "wrapped function",
			src:  `r.evaluate("() => { for (;;) {} }")()`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(t.Context(), &vm, "setup", `var caught = false; var r = new ShadowRealm();`); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			_, err := runScript(ctx, &vm, "loop", `try { `+tt.src+` } catch (e) { caught = true; }`)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v, want context.DeadlineExceeded", err)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

// TestTailCallStack checks the stack trace of an error thrown after tail calls, which replaced
// the frames of their callers.
func TestTailCallStack(t *testing.T) {
	var vm ekuma.VM
	v, err := runScript(t.Context(), &vm, "trace.js", `"use strict";
function a(n) { return b(n + 1); }
function b(n) { return c.call(null, n + 1); }
function c(n) { throw new Error("x" + n); }
function outer() { try { a(1); } catch (e) { return e.stack; } }
outer()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	want := "Error: x3\n    at c (trace.js:4:23)\n    at outer (trace.js:5:26)\n    at trace.js:6:1"
	if got := v.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// runScript parses src as a script of vm and evaluates it.
func runScript(ctx context.Context, vm *ekuma.VM, name, src string) (ekuma.Value, error) {
	return runScriptInRealm(ctx, vm.InitialRealm(), name, src)
}

func runScriptInRealm(ctx context.Context, realm *ekuma.Realm, name, src string) (ekuma.Value, error) {
	s, err := realm.ParseScript(ctx, name, src)
	if err != nil {
		return ekuma.Undefined(), err
	}
	return s.Evaluate(ctx)
}

func TestStringLengthLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates strings near MaxStringLength")
	}
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "built-in results longer than the string length limit",
			src: `var s = "x".repeat(` + strconv.Itoa(limits.MaxStringLength) + `);
				var r = [];
				// The short appends make t the tail of a builder, which the last one would extend
				// in place.
				function append() {
					var t = "0123456789";
					for (var i = 0; i < 4; i++) t += "0123456789";
					try { t += s; } catch (e) { if (t.length !== 50) throw new Error("changed"); throw e; }
				}
				// The same for prepends, which make u the head of a builder.
				function prepend() {
					var u = "0123456789";
					for (var i = 0; i < 4; i++) u = "0123456789" + u;
					try { u = s + u; } catch (e) { if (u.length !== 50) throw new Error("changed"); throw e; }
				}
				for (var f of [
					() => s.replace(/x/, "xx$'"),
					() => s.replace("x", () => "xx"),
					() => String.raw({raw: {length: 2 ** 53 - 1, 0: "x", 1: s}}),
					() => "x".concat(s, {toString() { throw 0; }}),
					() => Error.prototype.toString.call({name: s, message: "x"}),
					() => RegExp.prototype.toString.call({source: s, flags: ""}),
					() => Symbol(s).toString(),
					() => Object.prototype.toString.call({get [Symbol.toStringTag]() { return s; }}),
					() => Function("x", s, ""),
					() => ({[Symbol(s)]: function () {}}),
					append,
					prepend,
				]) {
					try { f(); r.push("no error"); } catch (e) { r.push(e instanceof RangeError); }
				}
				// The matches after the one whose replacement is too long are found first.
				var re = /x/g;
				try { "axbx".replace(re, s); } catch (e) { r.push(e instanceof RangeError, re.lastIndex, RegExp.leftContext); }
				// Iterator.prototype.join converts a value before it appends the separator.
				var converted = false;
				try { [1, {toString() { converted = true; return ""; }}].values().join(s); } catch (e) { r.push(e instanceof RangeError, converted); }
				r.join()`,
			want: "true,true,true,true,true,true,true,true,true,true,true,true,true,0,axb,true,true",
		},
		{
			name: "BigInt strings longer than the string length limit",
			src:  `try { (1n << (2n ** 30n - 1n)).toString(2); "no error"; } catch (e) { e instanceof RangeError; }`,
			want: "true",
		},
		{
			name: "hexadecimal strings longer than the string length limit",
			src:  `try { new Uint8Array(` + strconv.Itoa((limits.MaxStringLength+1)/2) + `).toHex(); "no error"; } catch (e) { e instanceof RangeError; }`,
			want: "true",
		},
		{
			name: "concatenations longer than the string length limit",
			src: `var s = "x".repeat(` + strconv.Itoa((limits.MaxStringLength+1)/2) + `);
				var r = [];
				for (var f of [() => s + s, () => ` + "`${s}${s}`" + `, () => "" + s + s]) {
					try { f(); r.push("no error"); } catch (e) { r.push(e instanceof RangeError); }
				}
				r.join()`,
			want: "true,true,true",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			v, err := runScript(t.Context(), &vm, tt.name, tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := toString(t, &vm, v); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestScriptCompletionValues(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "a statement without a value makes the script value undefined",
			src:  `1; if (false) {}`,
			want: "undefined",
		},
		{
			name: "an empty catch block makes the try statement value undefined",
			src:  `1; try { 2; throw 0; } catch (e) {}`,
			want: "undefined",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			v, err := runScript(t.Context(), &vm, tt.name, tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := toString(t, &vm, v); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestUnboundScript checks that VMs binding the same unbound script, each on its own goroutine,
// keep their own globals.
func TestUnboundScript(t *testing.T) {
	u, err := ekuma.ParseUnboundScript(t.Context(), "count.js", `globalThis.count = (globalThis.count ?? 0) + 1;
globalThis.count;`)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			var vm ekuma.VM
			s := vm.BindScript(u)
			for want := 1; want <= 2; want++ {
				v, err := s.Evaluate(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				if got := v.Int(); got != want {
					t.Errorf("evaluation %d: got %d, want %d", want, got, want)
				}
			}
		})
	}
	wg.Wait()
}

// TestUnboundScriptNames checks that the name of an unbound script is in its syntax errors and in
// the stack traces of its bound scripts.
func TestUnboundScriptNames(t *testing.T) {
	_, err := ekuma.ParseUnboundScript(t.Context(), "bad.js", "\n\nlet x = ;")
	se, ok := errors.AsType[*ekuma.SyntaxError](err)
	if !ok {
		t.Fatalf("got %v, want a *SyntaxError", err)
	}
	if se.File != "bad.js" || se.Line != 3 || se.Column != 9 {
		t.Errorf("got %s:%d:%d, want bad.js:3:9", se.File, se.Line, se.Column)
	}

	u, err := ekuma.ParseUnboundScript(t.Context(), "app.js", `function f() {
  throw new Error("boom");
}
try { f(); } catch (e) { e.stack; }`)
	if err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	v, err := vm.BindScript(u).Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := "Error: boom\n    at f (app.js:2:9)\n    at app.js:4:7"
	if got := v.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestUnboundScriptStackTraces checks that VMs binding the same unbound script, each on its own
// goroutine, get the positions of its code in their stack traces.
func TestUnboundScriptStackTraces(t *testing.T) {
	// The throw is more than 512 bytes into a line with non-ASCII characters.
	src := `const s = "` + strings.Repeat("é", 300) + `"; function f() { throw new Error("boom"); }
try { f(); } catch (e) { e.stack; }`
	u, err := ekuma.ParseUnboundScript(t.Context(), "app.js", src)
	if err != nil {
		t.Fatal(err)
	}
	want := "Error: boom\n    at f (app.js:1:336)\n    at app.js:2:7"
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			var vm ekuma.VM
			v, err := vm.BindScript(u).Evaluate(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			if got := v.String(); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
	wg.Wait()
}

// TestBindScriptRealm checks that a script bound to a realm runs in that realm.
func TestBindScriptRealm(t *testing.T) {
	u, err := ekuma.ParseUnboundScript(t.Context(), "global.js", `globalThis`)
	if err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	r := vm.NewRealm()
	v, err := r.BindScript(u).Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !v.Equal(r.Global()) {
		t.Error("the script did not run in the realm that it is bound to")
	}
}

// parseCase is a parser of scripts or modules. parse parses src with ctx, for the realm r of vm
// when the parser is not one for no particular VM.
type parseCase struct {
	unbound bool
	name    string
	parse   func(ctx context.Context, vm *ekuma.VM, r *ekuma.Realm, src string) error
}

// parseCases are the parsers of scripts and modules, except for the methods of [ekuma.VM], which
// are those of the initial realm.
var parseCases = []parseCase{
	{
		unbound: true,
		name:    "ParseUnboundScript",
		parse: func(ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, src string) error {
			_, err := ekuma.ParseUnboundScript(ctx, "test.js", src)
			return err
		},
	},
	{
		unbound: true,
		name:    "ParseUnboundModule",
		parse: func(ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, src string) error {
			_, err := ekuma.ParseUnboundModule(ctx, "test.mjs", src)
			return err
		},
	},
	{
		name: "Realm.ParseScript",
		parse: func(ctx context.Context, _ *ekuma.VM, r *ekuma.Realm, src string) error {
			_, err := r.ParseScript(ctx, "test.js", src)
			return err
		},
	},
	{
		name: "Realm.ParseModule",
		parse: func(ctx context.Context, _ *ekuma.VM, r *ekuma.Realm, src string) error {
			_, err := r.ParseModule(ctx, "test.mjs", src)
			return err
		},
	},
}

// longDecimalBigInt is a BigInt literal whose conversion takes far longer than 20 milliseconds.
var longDecimalBigInt = sync.OnceValue(func() string {
	return "1" + strings.Repeat("0", 1<<22) + "n"
})

// TestParseContextDoneBeforeStart checks that the parsers return the cause of a context that is
// already done without parsing: the source is not valid, and the error is not a SyntaxError.
func TestParseContextDoneBeforeStart(t *testing.T) {
	cause := errors.New("already canceled")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	cases := append(slices.Clip(parseCases), parseCase{
		name: "VM.ParseScript",
		parse: func(ctx context.Context, vm *ekuma.VM, _ *ekuma.Realm, src string) error {
			_, err := vm.ParseScript(ctx, "test.js", src)
			return err
		},
	}, parseCase{
		name: "VM.ParseModule",
		parse: func(ctx context.Context, vm *ekuma.VM, _ *ekuma.Realm, src string) error {
			_, err := vm.ParseModule(ctx, "test.mjs", src)
			return err
		},
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			if err := tc.parse(ctx, &vm, vm.NewRealm(), "("); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			if tc.unbound {
				vm.Global()
			} else {
				checkUnusable(t, func() { vm.Global() })
			}
		})
	}

	t.Run("Realm.ParseScript skips invalid UTF-8 scan", func(t *testing.T) {
		var realms [6]*ekuma.Realm
		for i := range realms {
			realms[i] = new(ekuma.VM).InitialRealm()
		}
		var index int
		invalidSrc := strings.Repeat("\xff", 1<<20)
		var allocs float64
		allocs = testing.AllocsPerRun(5, func() {
			r := realms[index]
			index++
			if _, err := r.ParseScript(ctx, "invalid.js", invalidSrc); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
		})
		if allocs > 2 {
			t.Errorf("Realm.ParseScript on canceled ctx allocated %.0f times (likely scanned/copied src)", allocs)
		}
	})
}

// TestParseContextDoneDuringParse checks that a context that becomes done while a long source is
// parsed stops the parse with its cause.
func TestParseContextDoneDuringParse(t *testing.T) {
	sources := []struct {
		name string
		src  string
	}{
		{
			name: "BigInt literal",
			src:  longDecimalBigInt(),
		},
		{
			name: "statements",
			src:  strings.Repeat("x;", 1<<20),
		},
	}
	for _, s := range sources {
		for _, tc := range parseCases {
			t.Run(s.name+"/"+tc.name, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				cause := errors.New("timed out")
				ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
				defer cancel()
				if err := tc.parse(ctx, &vm, r, s.src); !errors.Is(err, cause) {
					t.Errorf("got %v, want %v", err, cause)
				}
				if tc.unbound {
					vm.Global()
				} else {
					checkUnusable(t, func() { vm.Global() })
				}
			})
		}
	}
}

// TestParseContextDoneInFunc checks that when the context of a parse in a Func, or of the call
// that led to the Func, is done, the parse stops that call, and neither the Func nor JavaScript
// continues.
func TestParseContextDoneInFunc(t *testing.T) {
	t.Run("outer call canceled during UTF-8 scan", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			src := "//" + strings.Repeat("界", 1<<17)
			var polls int
			parse := vm.FuncOf("parse", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				restore := ekuma.SetParsePollHook(func() {
					polls++
					if polls == 1 {
						cancel()
						// Let the outer call's interruption reach the VM before the next chunk.
						synctest.Wait()
					}
				})
				defer restore()
				_, err := vm.ParseScript(t.Context(), "inner.js", src)
				return nil, err
			})
			if _, err := parse.Invoke(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("Invoke: got %v, want context.Canceled", err)
			}
			if polls != 1 {
				t.Errorf("parse polls = %d, want 1", polls)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	})

	for _, tc := range []struct {
		name string
		// outer returns the context of the script that calls the Func, t.Context() when nil.
		outer func(t *testing.T, cause error) context.Context
		parse func(t *testing.T, vm *ekuma.VM, cause error) error
	}{
		{
			name: "done before the parse",
			parse: func(t *testing.T, vm *ekuma.VM, cause error) error {
				ctx, cancel := context.WithCancelCause(t.Context())
				cancel(cause)
				_, err := vm.ParseScript(ctx, "inner.js", `1`)
				return err
			},
		},
		{
			name: "done during the parse",
			parse: func(t *testing.T, vm *ekuma.VM, cause error) error {
				ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
				defer cancel()
				_, err := vm.ParseModule(ctx, "inner.mjs", longDecimalBigInt())
				return err
			},
		},
		{
			name: "outer call done during the parse",
			outer: func(t *testing.T, cause error) context.Context {
				ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
				t.Cleanup(cancel)
				return ctx
			},
			parse: func(t *testing.T, vm *ekuma.VM, cause error) error {
				_, err := vm.ParseModule(t.Context(), "inner.mjs", longDecimalBigInt())
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("stopped")
			var continued bool
			parse := vm.FuncOf("parse", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				err := tc.parse(t, &vm, cause)
				continued = errors.Is(err, cause)
				return nil, err
			})
			if err := vm.Global().Set(t.Context(), "parse", parse); err != nil {
				t.Fatal(err)
			}
			outer := t.Context()
			if tc.outer != nil {
				outer = tc.outer(t, cause)
			}
			if _, err := runScript(outer, &vm, "outer.js", `try { parse(); } catch {} globalThis.after = true;`); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			if !continued {
				t.Error("nested parse did not return the cancellation cause")
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

// TestBindScriptLargeBigIntLiteral checks that binding a script with a large hexadecimal BigInt
// literal takes time linear in its size, and that the literal has its value.
func TestBindScriptLargeBigIntLiteral(t *testing.T) {
	const digits = 1 << 24
	src := "0x1" + strings.Repeat("0", digits-1) + "n === 1n << " + strconv.Itoa(4*(digits-1)) + "n"
	u, err := ekuma.ParseUnboundScript(t.Context(), "big.js", src)
	if err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	vm.InitialRealm()
	start := time.Now()
	s := vm.BindScript(u)
	if d := time.Since(start); d > linearTimeDeadline() {
		t.Errorf("BindScript took %v, want at most %v", d, linearTimeDeadline())
	}
	v, err := s.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("the literal does not have its value")
	}
}

func TestSegmenterSegmentCancellation(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "known ASCII string",
			src:  `const seg = new Intl.Segmenter("en", { granularity: "word" }); const s = "a ".repeat(1 << 17);`,
		},
		{
			name: "non-ASCII string",
			src:  `const seg = new Intl.Segmenter("ja", { granularity: "word" }); const s = "あ".repeat(1 << 17);`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			run(t, &vm, tc.src)
			s, err := vm.ParseScript(t.Context(), "segment", `seg.segment(s)`)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := s.Evaluate(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("Evaluate with canceled ctx: got %v, want %v", err, context.Canceled)
			}
		})
	}

	// Verify normal ASCII (short and long) and non-ASCII segmentation still work accurately.
	var vm ekuma.VM
	got := run(t, &vm, `
		const seg = new Intl.Segmenter("en", { granularity: "word" });
		const a = [...seg.segment("hi there")].map(x => x.segment + "@" + x.index).join(",");
		const b = [...seg.segment("a".repeat(20) + " b")].map(x => x.segment + "@" + x.index).join(",");
		const c = [...seg.segment("😀a")].map(x => x.segment + "@" + x.index).join(",");
		a + "|" + b + "|" + c;
	`)
	want := "hi@0, @2,there@3|aaaaaaaaaaaaaaaaaaaa@0, @20,b@21|😀@0,a@2"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseManyHandlers(t *testing.T) {
	var vm ekuma.VM
	src := "function f(){var a=1,b=2;" + strings.Repeat("[a,b]=[b,a];", 40000) + "}"
	if _, err := vm.ParseScript(t.Context(), "many-handlers.js", src); err != nil {
		t.Fatal(err)
	}
}

func TestWaitNotEqualDoesNotReadClock(t *testing.T) {
	var vm ekuma.VM
	vm.SetCanBlock(true)
	var calls int
	vm.SetClock(func() time.Time {
		calls++
		return time.Unix(0, 0)
	})
	got := run(t, &vm, `
		const ia = new Int32Array(new SharedArrayBuffer(4));
		const syncRes = Atomics.wait(ia, 0, 1, 100);
		const asyncRes = Atomics.waitAsync(ia, 0, 1, 100);
		syncRes + ":" + asyncRes.async + ":" + asyncRes.value;
	`)
	if got != "not-equal:false:not-equal" {
		t.Errorf("got %q, want %q", got, "not-equal:false:not-equal")
	}
	if calls != 0 {
		t.Errorf("clock called %d times on not-equal waits, want 0", calls)
	}
}

func TestWaitClockPanicAfterNotify(t *testing.T) {
	skipAgents(t)
	for _, mode := range []string{"async", "sync"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			var a, b, c ekuma.VM
			a.SetCanBlock(true)

			sab, err := runScript(ctx, &a, "init-a", "var sab = new SharedArrayBuffer(4); var ia = new Int32Array(sab); var res = []; sab")
			if err != nil {
				t.Fatal(err)
			}
			for _, vm := range []*ekuma.VM{&b, &c} {
				if err := vm.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(ctx, vm, "init", "var ia = new Int32Array(sab); var res = []; 0"); err != nil {
					t.Fatal(err)
				}
			}

			armed := true
			a.SetClock(func() time.Time {
				if armed {
					armed = false
					if _, err := runScript(ctx, &c, "wait-c", "Atomics.waitAsync(ia, 0, 0).value.then(v => res.push('c ' + v)); 0"); err != nil {
						t.Errorf("c waitAsync: %v", err)
					}
					v, err := runScript(ctx, &b, "notify-b", "Atomics.notify(ia, 0, 1)")
					if err != nil {
						t.Errorf("b notify: %v", err)
					} else if v.Float() != 1 {
						t.Errorf("b notify = %v, want 1", v.Float())
					}
					panic("clock panic")
				}
				return time.Now()
			})

			src := "Atomics.waitAsync(ia, 0, 0, 50).value.then(v => res.push('a ' + v)); 0"
			if mode == "sync" {
				src = "res.push('a ' + Atomics.wait(ia, 0, 0, 50)); 0"
			}
			var panicked bool
			func() {
				defer func() {
					if recover() != nil {
						panicked = true
					}
				}()
				_, _ = runScript(ctx, &a, "wait-a", src)
			}()
			if !panicked {
				t.Fatal("expected clock panic to propagate out of Eval")
			}

			checkUnusable(t, func() { a.AwaitJobs(ctx) })

			cCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			cHasJobs, err := c.AwaitJobs(cCtx)
			if err != nil {
				t.Fatalf("c.AwaitJobs: %v", err)
			}
			if !cHasJobs {
				t.Error("c.AwaitJobs = false, want true")
			}
			if got := run(t, &c, "JSON.stringify(res)"); got != `["c ok"]` {
				t.Errorf("c res = %s, want %s", got, `["c ok"]`)
			}
			if got, err := runScript(ctx, &b, "notify-left", "Atomics.notify(ia, 0)"); err != nil {
				t.Errorf("b trailing notify: %v", err)
			} else if got.Float() != 0 {
				t.Errorf("remaining waiters = %v, want 0", got.Float())
			}
		})
	}
}

func TestWaitClockPanicSecondRead(t *testing.T) {
	skipAgents(t)
	ctx := t.Context()
	var a, b, c ekuma.VM
	a.SetCanBlock(true)

	sab, err := runScript(ctx, &a, "init-a", "var sab = new SharedArrayBuffer(4); var ia = new Int32Array(sab); var res = []; sab")
	if err != nil {
		t.Fatal(err)
	}
	for _, vm := range []*ekuma.VM{&b, &c} {
		if err := vm.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(ctx, vm, "init", "var ia = new Int32Array(sab); var res = []; 0"); err != nil {
			t.Fatal(err)
		}
	}

	var calls int
	a.SetClock(func() time.Time {
		calls++
		if calls == 2 {
			if _, err := runScript(ctx, &c, "wait-c", "Atomics.waitAsync(ia, 0, 0).value.then(v => res.push('c ' + v)); 0"); err != nil {
				t.Errorf("c waitAsync: %v", err)
			}
			v, err := runScript(ctx, &b, "notify-b", "Atomics.notify(ia, 0, 1)")
			if err != nil {
				t.Errorf("b notify: %v", err)
			} else if v.Float() != 1 {
				t.Errorf("b notify = %v, want 1", v.Float())
			}
			panic("clock panic")
		}
		return time.Now()
	})

	var panicked bool
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_, _ = runScript(ctx, &a, "wait-a", "res.push('a ' + Atomics.wait(ia, 0, 0, 20)); 0")
	}()
	if !panicked {
		t.Fatal("expected clock panic to propagate out of Eval")
	}

	checkUnusable(t, func() { a.SetClock(nil) })
	// The notification committed to a before its clock panicked.
	if got := run(t, &b, "Atomics.notify(ia, 0)"); got != "1" {
		t.Errorf("remaining waiters = %v, want 1", got)
	}
}

func TestWaitClockPanicNoNotify(t *testing.T) {
	skipAgents(t)
	tests := []struct {
		name      string
		panicCall int
	}{
		{
			name:      "firstRead",
			panicCall: 1,
		},
		{
			name:      "secondRead",
			panicCall: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			var a, b, c ekuma.VM
			a.SetCanBlock(true)

			sab, err := runScript(ctx, &a, "init-a", "var sab = new SharedArrayBuffer(4); var ia = new Int32Array(sab); var res = []; sab")
			if err != nil {
				t.Fatal(err)
			}
			for _, vm := range []*ekuma.VM{&b, &c} {
				if err := vm.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(ctx, vm, "init", "var ia = new Int32Array(sab); var res = []; 0"); err != nil {
					t.Fatal(err)
				}
			}

			if _, err := runScript(ctx, &c, "wait-c", "Atomics.waitAsync(ia, 0, 0).value.then(v => res.push('c ' + v)); 0"); err != nil {
				t.Fatalf("c waitAsync: %v", err)
			}

			var calls int
			a.SetClock(func() time.Time {
				calls++
				if calls == tt.panicCall {
					panic("clock panic")
				}
				return time.Now()
			})

			var panicked bool
			func() {
				defer func() {
					if recover() != nil {
						panicked = true
					}
				}()
				_, _ = runScript(ctx, &a, "wait-a", "res.push('a ' + Atomics.wait(ia, 0, 0, 20)); 0")
			}()
			if !panicked {
				t.Fatal("expected clock panic to propagate out of Eval")
			}

			checkUnusable(t, func() { a.SetClock(nil) })
			if got := run(t, &c, "JSON.stringify(res)"); got != `[]` {
				t.Errorf("c res = %s, want []", got)
			}
			if got, err := runScript(ctx, &b, "notify-left", "Atomics.notify(ia, 0)"); err != nil {
				t.Errorf("b trailing notify: %v", err)
			} else if got.Float() != 1 {
				t.Errorf("remaining waiters = %v, want 1", got.Float())
			}
			waitCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			if _, err := c.AwaitJobs(waitCtx); err != nil {
				t.Fatal(err)
			}
			if got := run(t, &c, "JSON.stringify(res)"); got != `["c ok"]` {
				t.Errorf("c res = %s, want a notification", got)
			}
		})
	}
}

// TestBindScriptInCanceledCallback checks that BindScript completes without panicking when
// called inside a host callback after the active context has been canceled, and that the
// enclosing evaluation still unwinds with the cancellation cause once the callback returns.
func TestBindScriptInCanceledCallback(t *testing.T) {
	u, err := ekuma.ParseUnboundScript(t.Context(), "bound.js", `globalThis.tag`)
	if err != nil {
		t.Fatal(err)
	}
	binders := []struct {
		name string
		bind func(vm *ekuma.VM, r *ekuma.Realm) *ekuma.Script
	}{
		{
			name: "VM",
			bind: func(vm *ekuma.VM, _ *ekuma.Realm) *ekuma.Script {
				return vm.BindScript(u)
			},
		},
		{
			name: "Realm",
			bind: func(_ *ekuma.VM, r *ekuma.Realm) *ekuma.Script {
				return r.BindScript(u)
			},
		},
	}
	for _, b := range binders {
		t.Run("Func/"+b.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				cause := errors.New("canceled in Func")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var bound *ekuma.Script
				var afterBind bool
				var panicked any
				fn := vm.FuncOf("trigger", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					defer func() {
						panicked = recover()
					}()
					cancel(cause)
					synctest.Wait()
					bound = b.bind(&vm, r)
					afterBind = true
					return nil, nil
				})
				if err := vm.Global().Set(t.Context(), "trigger", fn); err != nil {
					t.Fatal(err)
				}
				s, err := vm.ParseScript(t.Context(), "main.js", `trigger(); globalThis.after = true;`)
				if err != nil {
					t.Fatal(err)
				}

				_, err = s.Evaluate(ctx)
				if !errors.Is(err, cause) {
					t.Errorf("Evaluate error = %v, want %v", err, cause)
				}
				if panicked != nil {
					t.Errorf("BindScript panicked with %T (%v)", panicked, panicked)
				}
				if !afterBind {
					t.Errorf("host callback did not reach statement after BindScript")
				}
				if bound == nil {
					t.Fatal("BindScript returned nil")
				}
				checkUnusable(t, func() { bound.Evaluate(t.Context()) })
			})
		})

		t.Run("SetModuleLoader/"+b.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				cause := errors.New("canceled in SetModuleLoader")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var bound *ekuma.Script
				var afterBind bool
				var panicked any
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					defer func() {
						panicked = recover()
					}()
					cancel(cause)
					synctest.Wait()
					bound = b.bind(&vm, r)
					afterBind = true
					return vm.NewSyntheticModule(req.Specifier, nil), nil
				})
				m, err := vm.ParseModule(t.Context(), "main.mjs", `import "dep"; globalThis.after = true;`)
				if err != nil {
					t.Fatal(err)
				}

				_, err = m.Evaluate(ctx)
				if !errors.Is(err, cause) {
					t.Errorf("Evaluate error = %v, want %v", err, cause)
				}
				if panicked != nil {
					t.Errorf("BindScript panicked with %T (%v)", panicked, panicked)
				}
				if !afterBind {
					t.Errorf("module loader did not reach statement after BindScript")
				}
				if bound == nil {
					t.Fatal("BindScript returned nil")
				}
				checkUnusable(t, func() { bound.Evaluate(t.Context()) })
			})
		})
	}
}

func TestShadowRealmBoundaryErrors(t *testing.T) {
	var vm ekuma.VM
	run(t, &vm, `const shadow = new ShadowRealm(), f = shadow.evaluate("x => ({})")`)
	const boundary = "only primitives and callable objects can cross the boundary of a ShadowRealm"
	for expr, want := range map[string]string{
		"f({})":      boundary,
		"f.call({})": boundary,
		"f()":        boundary,
		`f(Object.defineProperty(() => {}, "name", {get() {throw 1}}))`: "cannot wrap the function for the ShadowRealm",
		`shadow.evaluate("() => {throw 1}")()`:                          "the wrapped function threw",
	} {
		got := run(t, &vm, `try { `+expr+`; "returned" } catch (e) { e instanceof TypeError && e.message }`)
		if got != want {
			t.Errorf("%s = %q, want caller TypeError %q", expr, got, want)
		}
	}
}

func TestShadowRealmPrimitiveLifetime(t *testing.T) {
	for _, tc := range []struct {
		name string
		expr string
	}{
		{
			name: "substring",
			expr: `"abcdefghijklmnop".slice(1)`,
		},
		{
			name: "key",
			expr: `Object.keys({日本語名: 1})[0]`,
		},
		{
			name: "symbol",
			expr: `Symbol("abcdefghijklmnop".slice(1))`,
		},
		{
			name: "registry",
			expr: `Symbol.for("abcdefghijklmnop".slice(1))`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			var shadow weak.Pointer[ekuma.Realm]
			vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				shadow = weak.Make(req.Realm)
				return req.Realm.ParseModule(ctx, req.Specifier, "")
			})
			src := "new ShadowRealm().evaluate('import(\"marker\"); " + tc.expr + "')"
			v, err := runScript(t.Context(), &vm, "shadow", src)
			if err != nil {
				t.Fatal(err)
			}
			if shadow == (weak.Pointer[ekuma.Realm]{}) {
				t.Fatal("marker was not imported")
			}
			switch tc.name {
			case "substring":
				if v.String() != "bcdefghijklmnop" {
					t.Errorf("substring = %q", v)
				}
			case "key":
				// Reuse the key first interned in the shadow realm as a literal.
				v, err = runScript(t.Context(), &vm, "key", `"日本語名"`)
				if err != nil {
					t.Fatal(err)
				}
				if ekuma.ObjectCreationRealm(v) != vm.InitialRealm() {
					t.Error("reused string belongs to the wrong realm")
				}
				n, err := v.Get(t.Context(), "length")
				if err != nil {
					t.Fatal(err)
				}
				if n.Float() != 4 {
					t.Errorf("length = %v, want 4", n)
				}
			}
			for range 5 {
				runtime.GC()
			}
			if shadow.Value() != nil {
				t.Error("retaining the primitive kept the shadow realm alive")
			}
			runtime.KeepAlive(v)
		})
	}
}

func TestShadowRealmStringOwnership(t *testing.T) {
	var vm ekuma.VM
	values, err := runScript(t.Context(), &vm, "strings", `(() => {
		const r = new ShadowRealm();
		return [r.evaluate('"ab"'),
			r.evaluate('() => "abcdefghijklmnop".slice(1)')(),
			r.evaluate('(function wrappedName(){})').name];
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"ab", "bcdefghijklmnop", "wrappedName"} {
		v, err := values.Index(t.Context(), i)
		if err != nil {
			t.Fatal(err)
		}
		if v.String() != want || ekuma.ObjectCreationRealm(v) != vm.InitialRealm() {
			t.Errorf("string %d = %q, want %q in the caller realm", i, v.String(), want)
		}
	}
}

func TestScriptErrorConcurrentError(t *testing.T) {
	var vm ekuma.VM
	_, err := runScript(t.Context(), &vm, "throw.js", `function boom() { throw new Error("kaboom"); } boom();`)
	se, ok := errors.AsType[*ekuma.ScriptError](err)
	if !ok {
		t.Fatalf("got %v, want *ScriptError", err)
	}

	const goroutines = 8
	results := make([]string, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := range goroutines {
		go func(i int) {
			defer wg.Done()
			results[i] = se.Error()
		}(i)
	}
	wg.Wait()

	stackVal, err := se.Value.Get(t.Context(), "stack")
	if err != nil {
		t.Fatalf("Get(stack): %v", err)
	}
	want := stackVal.String()
	for i, got := range results {
		if got != want {
			t.Errorf("goroutine %d: got %q, want %q", i, got, want)
		}
	}
}

func TestValueEqualReversedString(t *testing.T) {
	const makePrependedJS = `
		function makePrepended(chunk, count) {
			let s = "tail0123456789";
			for (let i = 0; i < count; i++) {
				s = chunk + s;
			}
			return s;
		}
	`

	t.Run("concurrent", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(t.Context(), &vm, "setup.js", makePrependedJS); err != nil {
			t.Fatal(err)
		}
		medPrep, err := runScript(t.Context(), &vm, "med.js", `makePrepended("ab", 10)`)
		if err != nil {
			t.Fatal(err)
		}
		medPrep2, err := runScript(t.Context(), &vm, "med2.js", `makePrepended("ab", 10)`)
		if err != nil {
			t.Fatal(err)
		}
		largePrep, err := runScript(t.Context(), &vm, "large.js", `makePrepended("0123456789abcdef".repeat(64), 1030)`)
		if err != nil {
			t.Fatal(err)
		}

		medNormal := vm.ValueOf(strings.Repeat("ab", 10) + "tail0123456789")
		medDiff := vm.ValueOf(strings.Repeat("ab", 10) + "tail012345678X")
		largeStr := strings.Repeat(strings.Repeat("0123456789abcdef", 64), 1030) + "tail0123456789"
		largeNormal := vm.ValueOf(largeStr)
		largeDiff := vm.ValueOf(largeStr[:len(largeStr)-1] + "X")

		const goroutines = 8
		var wg sync.WaitGroup
		wg.Add(goroutines)
		for range goroutines {
			go func() {
				defer wg.Done()
				if !medPrep.Equal(medNormal) || !medNormal.Equal(medPrep) {
					t.Error("medium prepended string did not equal matching normal string")
				}
				if !medPrep.Equal(medPrep2) {
					t.Error("medium prepended string did not equal matching prepended string")
				}
				if medPrep.Equal(medDiff) || medDiff.Equal(medPrep) {
					t.Error("medium prepended string unexpectedly equaled different normal string")
				}
				if !largePrep.Equal(largeNormal) || !largeNormal.Equal(largePrep) {
					t.Error("large prepended string did not equal matching normal string")
				}
				if largePrep.Equal(largeDiff) || largeDiff.Equal(largePrep) {
					t.Error("large prepended string unexpectedly equaled different normal string")
				}
			}()
		}
		wg.Wait()
	})

	t.Run("canceled_callback", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(t.Context(), &vm, "setup.js", makePrependedJS); err != nil {
				t.Fatal(err)
			}
			largeStr := strings.Repeat(strings.Repeat("0123456789abcdef", 64), 1030) + "tail0123456789"
			largeNormal := vm.ValueOf(largeStr)
			largeDiff := vm.ValueOf(largeStr[:len(largeStr)-1] + "X")

			cause := errors.New("canceled in Func")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			var panicked any
			var eqMatch, eqDiff bool
			var afterEqual bool
			fn := vm.FuncOf("check", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
				defer func() {
					panicked = recover()
				}()
				cancel(cause)
				synctest.Wait()
				eqMatch = args[0].Equal(largeNormal)
				eqDiff = args[0].Equal(largeDiff)
				afterEqual = true
				return nil, nil
			})
			if err := vm.Global().Set(t.Context(), "check", fn); err != nil {
				t.Fatal(err)
			}
			_, err := runScript(ctx, &vm, "run.js", `check(makePrepended("0123456789abcdef".repeat(64), 1030))`)
			if panicked != nil {
				t.Fatalf("Value.Equal panicked inside canceled callback: %v", panicked)
			}
			if !afterEqual {
				t.Error("callback did not complete past Value.Equal")
			}
			if !eqMatch {
				t.Error("Value.Equal(largeNormal) = false, want true")
			}
			if eqDiff {
				t.Error("Value.Equal(largeDiff) = true, want false")
			}
			if !errors.Is(err, cause) {
				t.Errorf("Evaluate error = %v, want cause %v", err, cause)
			}
		})
	})

	t.Run("unusable_vm", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(t.Context(), &vm, "setup.js", makePrependedJS); err != nil {
			t.Fatal(err)
		}
		largePrep, err := runScript(t.Context(), &vm, "large.js", `makePrepended("0123456789abcdef".repeat(64), 1030)`)
		if err != nil {
			t.Fatal(err)
		}
		largeStr := strings.Repeat(strings.Repeat("0123456789abcdef", 64), 1030) + "tail0123456789"
		largeNormal := vm.ValueOf(largeStr)
		largeDiff := vm.ValueOf(largeStr[:len(largeStr)-1] + "X")

		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := runScript(canceled, &vm, "cancel.js", `1`); !errors.Is(err, context.Canceled) {
			t.Fatalf("Evaluate with canceled context: got %v, want context.Canceled", err)
		}

		if !largePrep.Equal(largeNormal) {
			t.Error("Value.Equal(largeNormal) on unusable VM = false, want true")
		}
		if largePrep.Equal(largeDiff) {
			t.Error("Value.Equal(largeDiff) on unusable VM = true, want false")
		}
	})
}

func TestDateStringLengthLimit(t *testing.T) {
	if testing.Short() && !limits.SmallAddressSpace {
		t.Skip("allocates a zone name near MaxStringLength")
	}
	zone := time.FixedZone(strings.Repeat("X", limits.MaxStringLength-1), 0)
	for _, local := range []bool{false, true} {
		var vm ekuma.VM
		if local {
			if runtime.GOOS == "js" {
				continue
			}
			prev := time.Local
			defer func() { time.Local = prev }()
			time.Local = zone
		} else {
			vm.SetTimeZone(zone)
		}
		v, err := runScript(t.Context(), &vm, "date.js", `
			[() => Date(), () => new Date(0).toString(), () => new Date(0).toTimeString()]
				.map(f => {
					try { f(); return false; } catch (e) { return e instanceof RangeError; }
				}).join();
		`)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != "true,true,true" {
			t.Errorf("time.Local=%v: RangeErrors for Date(), toString(), toTimeString() = %s", local, got)
		}
	}
}
