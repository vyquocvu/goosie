// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
)

// setUpContinuationData defines run(data, f), which calls f with data as the continuation
// data, and current(), which returns the continuation data.
func setUpContinuationData(t *testing.T, vm *ekuma.VM) {
	t.Helper()
	funcs := map[string]ekuma.Func{
		"run": func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			var result ekuma.Value
			var err error
			vm.WithContinuationData(args[0].String(), func() {
				result, err = args[1].Invoke(ctx)
			})
			return result, err
		},
		"current": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			return vm.ContinuationData(), nil
		},
	}
	for name, f := range funcs {
		if err := vm.Global().Set(t.Context(), name, vm.FuncOf(name, f)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestContinuationData(t *testing.T) {
	tests := []struct {
		name string
		srcs []string
		want string
	}{
		{
			name: "await in overlapping scopes",
			srcs: []string{`
var seen = [];
run("A", async () => { await 0; seen.push(current()); });
run("B", async () => { await 0; seen.push(current()); });`},
			want: "A,B",
		},
		{
			name: "handlers registered in different scopes and resolved in another",
			srcs: []string{`
var seen = [];
var resolve;
var p = new Promise(r => { resolve = r; });
run("A", () => p.then(() => seen.push(current())));
run("B", () => p.then(() => seen.push(current())));
run("C", () => resolve());`},
			want: "A,B",
		},
		{
			name: "awaited thenable rejected in another scope",
			srcs: []string{`
var seen = [];
var reject;
var thenable = {
	then(_, r) {
		seen.push("then " + current());
		reject = r;
	},
};
run("A", async () => {
	try {
		await thenable;
	} catch {
		seen.push("catch " + current());
	}
});`, `
run("B", () => reject());`},
			want: "then A,catch A",
		},
		{
			name: "nested scope",
			srcs: []string{`
var seen = [];
run("A", () => {
	run("B", async () => { await 0; seen.push(current()); });
	seen.push(current());
});`},
			want: "A,B",
		},
		{
			name: "queued async generator next calls",
			srcs: []string{`
var seen = [];
var resolveFirst;
async function* gen() {
	seen.push("step1:" + current());
	await new Promise(r => { resolveFirst = r; });
	seen.push("after1:" + current());
	yield 1;
	seen.push("step2:" + current());
	await 0;
	seen.push("after2:" + current());
	yield 2;
}
var g = gen();
run("A", () => g.next());
run("B", () => g.next());`, `
run("C", () => resolveFirst());`},
			want: "step1:A,after1:A,step2:B,after2:B",
		},
		{
			name: "queued async generator return thenable while executing and draining",
			srcs: []string{`
var seen = [];
var resolveFirst;
async function* gen() {
	await new Promise(r => { resolveFirst = r; });
	yield 1;
}
var g = gen();
run("A", () => g.next());
run("B", () => g.return({
	then(resolve) {
		seen.push("retB:" + current());
		resolve(2);
	},
}));
run("C", () => g.return({
	then(resolve) {
		seen.push("retC:" + current());
		resolve(3);
	},
}));`, `
run("D", () => resolveFirst());`},
			want: "retB:B,retC:C",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			setUpContinuationData(t, &vm)
			for _, src := range tt.srcs {
				run(t, &vm, src)
			}
			if got := run(t, &vm, `seen.join()`); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// pendingReaction makes a pending promise with the reaction handler handler, registered with
// the continuation data "A", and returns the function that resolves the promise.
func pendingReaction(t *testing.T, vm *ekuma.VM, handler string) ekuma.Value {
	t.Helper()
	setUpContinuationData(t, vm)
	run(t, vm, `
var resolve;
var p = new Promise(r => { resolve = r; });
run("A", () => p.then(`+handler+`));`)
	resolve, err := vm.Global().Get(t.Context(), "resolve")
	if err != nil {
		t.Fatal(err)
	}
	return resolve
}

func TestContinuationDataJobPanic(t *testing.T) {
	var vm ekuma.VM
	marker := new(int)
	if err := vm.Global().Set(t.Context(), "bad", vm.FuncOf("bad", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		panic(marker)
	})); err != nil {
		t.Fatal(err)
	}
	resolve := pendingReaction(t, &vm, `() => bad()`)
	vm.WithContinuationData("B", func() {
		if got := recoverHostPanic(func() {
			_, _ = resolve.Invoke(t.Context())
		}); got != marker {
			t.Errorf("recovered %v, want the panic of bad", got)
		}
		checkUnusable(t, func() { vm.ContinuationData() })
	})
}

func TestContinuationDataJobCanceled(t *testing.T) {
	var vm ekuma.VM
	resolve := pendingReaction(t, &vm, `() => { for (;;) {} }`)
	vm.WithContinuationData("B", func() {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := resolve.Invoke(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Invoke: got %v, want context.DeadlineExceeded", err)
		}
		checkUnusable(t, func() { vm.ContinuationData() })
	})
}

func TestWithContinuationDataPanic(t *testing.T) {
	var vm ekuma.VM
	marker := new(int)
	vm.WithContinuationData("outer", func() {
		if got := recoverHostPanic(func() {
			vm.WithContinuationData("inner", func() {
				panic(marker)
			})
		}); got != marker {
			t.Errorf("recovered %v, want %v", got, marker)
		}
		if got, want := vm.ContinuationData(), "outer"; got != want {
			t.Errorf("ContinuationData: got %v, want %v", got, want)
		}
	})
}

func TestContinuationDataFinalizationRegistry(t *testing.T) {
	var vm ekuma.VM
	setUpContinuationData(t, &vm)
	run(t, &vm, `
globalThis.seen = "pending";
run("A", () => {
	globalThis.registry = new FinalizationRegistry(() => { seen = current(); });
});
registry.register({}, 0);`)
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
	if got, want := run(t, &vm, `seen`), "A"; got != want {
		t.Errorf("seen: got %q, want %q", got, want)
	}
}

func TestContinuationDataAsyncModuleImporters(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	setUpContinuationData(t, &vm)
	run(t, &vm, `
globalThis.log = [];
globalThis.leafPromise = new Promise(r => { globalThis.resolveLeaf = r; });
`)

	leaf, err := vm.ParseModule(ctx, "leaf", `
log.push("leaf-before:" + String(current()));
await leafPromise;
log.push("leaf-after:" + String(current()));
`)
	if err != nil {
		t.Fatal(err)
	}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Specifier == "leaf" {
			return leaf, nil
		}
		return nil, errors.New("unknown module: " + req.Specifier)
	})

	parseAndLink := func(name, src string) *ekuma.Module {
		t.Helper()
		m, err := vm.ParseModule(ctx, name, src)
		if err != nil {
			t.Fatalf("ParseModule(%s): %v", name, err)
		}
		if err := m.LoadRequestedModules(ctx); err != nil {
			t.Fatalf("LoadRequestedModules(%s): %v", name, err)
		}
		if err := m.Link(ctx); err != nil {
			t.Fatalf("Link(%s): %v", name, err)
		}
		return m
	}

	if err := leaf.Link(ctx); err != nil {
		t.Fatal(err)
	}
	syncB := parseAndLink("sync-B", `
import "leaf";
log.push("sync-B-top:" + String(current()));
Promise.resolve().then(() => log.push("sync-B-then:" + String(current())));
`)
	asyncB := parseAndLink("async-B", `
import "leaf";
log.push("async-B-before:" + String(current()));
Promise.resolve().then(() => log.push("async-B-then:" + String(current())));
await 0;
log.push("async-B-after:" + String(current()));
`)
	syncNil := parseAndLink("sync-nil", `
import "leaf";
log.push("sync-nil-top:" + String(current()));
Promise.resolve().then(() => log.push("sync-nil-then:" + String(current())));
`)
	asyncNil := parseAndLink("async-nil", `
import "leaf";
log.push("async-nil-before:" + String(current()));
Promise.resolve().then(() => log.push("async-nil-then:" + String(current())));
await 0;
log.push("async-nil-after:" + String(current()));
`)

	var leafEval, syncBEval, asyncBEval, syncNilEval, asyncNilEval ekuma.Value
	vm.WithContinuationData("tenant-A", func() {
		leafEval, err = leaf.Evaluate(ctx)
	})
	if err != nil {
		t.Fatalf("leaf.Evaluate: %v", err)
	}
	vm.WithContinuationData("tenant-B", func() {
		syncBEval, err = syncB.Evaluate(ctx)
		if err == nil {
			asyncBEval, err = asyncB.Evaluate(ctx)
		}
	})
	if err != nil {
		t.Fatalf("tenant-B Evaluate: %v", err)
	}
	syncNilEval, err = syncNil.Evaluate(ctx)
	if err != nil {
		t.Fatalf("syncNil.Evaluate: %v", err)
	}
	asyncNilEval, err = asyncNil.Evaluate(ctx)
	if err != nil {
		t.Fatalf("asyncNil.Evaluate: %v", err)
	}

	if err := vm.Global().Set(ctx, "syncBEval", syncBEval); err != nil {
		t.Fatal(err)
	}
	vm.WithContinuationData("tenant-C", func() {
		run(t, &vm, `syncBEval.then(() => log.push("sync-B-eval-then:" + String(current())));`)
	})

	run(t, &vm, `resolveLeaf()`)

	for _, tc := range []struct {
		name string
		val  ekuma.Value
	}{
		{
			name: "leaf",
			val:  leafEval,
		},
		{
			name: "sync-B",
			val:  syncBEval,
		},
		{
			name: "async-B",
			val:  asyncBEval,
		},
		{
			name: "sync-nil",
			val:  syncNilEval,
		},
		{
			name: "async-nil",
			val:  asyncNilEval,
		},
	} {
		if state, _ := tc.val.PromiseState(); state != ekuma.PromiseFulfilled {
			t.Errorf("%s state = %v, want fulfilled", tc.name, state)
		}
	}

	want := "leaf-before:tenant-A," +
		"leaf-after:tenant-A," +
		"sync-B-top:tenant-B," +
		"async-B-before:tenant-B," +
		"sync-nil-top:null," +
		"async-nil-before:null," +
		"sync-B-then:tenant-B," +
		"sync-B-eval-then:tenant-C," +
		"async-B-then:tenant-B," +
		"async-B-after:tenant-B," +
		"sync-nil-then:null," +
		"async-nil-then:null," +
		"async-nil-after:null"
	if got := run(t, &vm, `log.join(",")`); got != want {
		t.Errorf("log:\n got %q\nwant %q", got, want)
	}
}

func TestCrossRealmContinuationDataAsyncModuleImporters(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	rDep := vm.NewRealm()
	rImp := vm.NewRealm()

	depP, depRes := rDep.NewPromise()
	if err := rDep.Global().Set(ctx, "depPromise", depP); err != nil {
		t.Fatal(err)
	}

	type entry struct {
		label      string
		enteredDep bool
		enteredImp bool
		data       any
	}
	var entries []entry
	record := func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		entries = append(entries, entry{
			label:      args[0].String(),
			enteredDep: ekuma.IsEnteredRealm(rDep),
			enteredImp: ekuma.IsEnteredRealm(rImp),
			data:       vm.ContinuationData(),
		})
		return nil, nil
	}
	if err := rDep.Global().Set(ctx, "record", rDep.FuncOf("record", record)); err != nil {
		t.Fatal(err)
	}
	if err := rImp.Global().Set(ctx, "record", rImp.FuncOf("record", record)); err != nil {
		t.Fatal(err)
	}

	depMod, err := rDep.ParseModule(ctx, "dep.mjs", `
record("dep-before");
await depPromise;
record("dep-after");
export const x = 7;
`)
	if err != nil {
		t.Fatal(err)
	}
	syncImpMod, err := rImp.ParseModule(ctx, "syncImp.mjs", `
import { x } from "dep.mjs";
record("sync-imp:" + x);
Promise.resolve().then(() => record("sync-imp-then"));
`)
	if err != nil {
		t.Fatal(err)
	}
	asyncImpMod, err := rImp.ParseModule(ctx, "asyncImp.mjs", `
import { x } from "dep.mjs";
record("async-imp-before:" + x);
await 0;
record("async-imp-after");
`)
	if err != nil {
		t.Fatal(err)
	}

	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Specifier == "dep.mjs" {
			return depMod, nil
		}
		return nil, errors.New("unknown module: " + req.Specifier)
	})

	var depEval, syncEval, asyncEval ekuma.Value
	vm.WithContinuationData("tenant-A", func() {
		depEval, err = depMod.Evaluate(ctx)
	})
	if err != nil {
		t.Fatalf("depMod.Evaluate: %v", err)
	}
	vm.WithContinuationData("tenant-B", func() {
		syncEval, err = syncImpMod.Evaluate(ctx)
		if err == nil {
			asyncEval, err = asyncImpMod.Evaluate(ctx)
		}
	})
	if err != nil {
		t.Fatalf("importer Evaluate: %v", err)
	}

	vm.WithContinuationData("tenant-C", func() {
		err = depRes.Resolve(ctx, nil)
	})
	if err != nil {
		t.Fatalf("depRes.Resolve: %v", err)
	}

	for _, tc := range []struct {
		name string
		val  ekuma.Value
	}{
		{
			name: "dep",
			val:  depEval,
		},
		{
			name: "syncImp",
			val:  syncEval,
		},
		{
			name: "asyncImp",
			val:  asyncEval,
		},
	} {
		if state, _ := tc.val.PromiseState(); state != ekuma.PromiseFulfilled {
			t.Errorf("%s state = %v, want fulfilled", tc.name, state)
		}
	}

	want := []entry{
		{
			label:      "dep-before",
			enteredDep: true,
			enteredImp: false,
			data:       "tenant-A",
		},
		{
			label:      "dep-after",
			enteredDep: true,
			enteredImp: false,
			data:       "tenant-A",
		},
		{
			label:      "sync-imp:7",
			enteredDep: false,
			enteredImp: true,
			data:       "tenant-B",
		},
		{
			label:      "async-imp-before:7",
			enteredDep: false,
			enteredImp: true,
			data:       "tenant-B",
		},
		{
			label:      "sync-imp-then",
			enteredDep: false,
			enteredImp: true,
			data:       "tenant-B",
		},
		{
			label:      "async-imp-after",
			enteredDep: false,
			enteredImp: true,
			data:       "tenant-B",
		},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries: got %v, want %v", entries, want)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("entries[%d]: got %+v, want %+v", i, entries[i], want[i])
		}
	}
}
