// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestFinalizationRegistryDeadTokenCleanup(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	cb := cx.NewFunction("cb", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		return heap.Undefined
	})
	frObj := cx.NewFinalizationRegistryObject(cx.Intrinsic(heap.IntrinsicObjectPrototype), cb.Object())
	fr := engine.FinalizationRegistryData(heap.ObjectValue(frObj))
	if fr == nil {
		t.Fatal("FinalizationRegistryData returned nil")
	}

	target := cx.NewPlainObject()
	const count = 64
	func() {
		for i := range count {
			tok := cx.NewPlainObject()
			fr.Register(nil, target, heap.Number(float64(i)), tok)
		}
	}()

	var cells, tokens, tokenCleanups int
	for range 40 {
		runtime.GC()
		engine.RunFinalizationCleanups(cx)
		cells, tokens, tokenCleanups, _, _ = engine.FinalizationRegistryStats(fr)
		if tokens == 0 && tokenCleanups == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if cells != count {
		t.Errorf("cells = %d, want %d (live target must stay registered)", cells, count)
	}
	if tokens != 0 {
		t.Errorf("tokens = %d, want 0 after ephemeral tokens collected", tokens)
	}
	if tokenCleanups != 0 {
		t.Errorf("tokenCleanups = %d, want 0 after ephemeral tokens collected", tokenCleanups)
	}

	// Re-registering the same live token after Unregister must remain active.
	liveTok := cx.NewPlainObject()
	fr.Register(nil, target, heap.Number(1), liveTok)
	if !fr.Unregister(nil, liveTok) {
		t.Errorf("first Unregister(liveTok) = false, want true")
	}
	fr.Register(nil, target, heap.Number(2), liveTok)
	runtime.GC()
	engine.RunFinalizationCleanups(cx)
	if !fr.Unregister(nil, liveTok) {
		t.Errorf("second Unregister(liveTok) after re-register = false, want true")
	}
	runtime.KeepAlive(target)
	runtime.KeepAlive(liveTok)
	runtime.KeepAlive(frObj)
}

func TestFinalizationRegistryMapShrinkAndQueueCap(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	cb := cx.NewFunction("cb", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		return heap.Undefined
	})
	frObj := cx.NewFinalizationRegistryObject(cx.Intrinsic(heap.IntrinsicObjectPrototype), cb.Object())
	fr := engine.FinalizationRegistryData(heap.ObjectValue(frObj))
	if fr == nil {
		t.Fatal("FinalizationRegistryData returned nil")
	}

	const peak = 256
	target := cx.NewPlainObject()
	toks := make([]heap.Value, peak)
	for i := range peak {
		toks[i] = cx.NewPlainObject()
		fr.Register(nil, target, heap.Number(float64(i)), toks[i])
	}

	// Unregister most tokens to trigger partial map compaction.
	const keep = 6
	for i := range peak - keep {
		if !fr.Unregister(nil, toks[i]) {
			t.Fatalf("Unregister(%d) = false, want true", i)
		}
	}
	cells, tokens, tokenCleanups, peakCells, peakTokens := engine.FinalizationRegistryStats(fr)
	if cells != keep || tokens != keep || tokenCleanups != keep {
		t.Errorf("after partial unregister: cells=%d tokens=%d tokenCleanups=%d, want %d", cells, tokens, tokenCleanups, keep)
	}
	if peakCells >= peak || peakTokens >= peak {
		t.Errorf("after partial unregister: peakCells=%d peakTokens=%d, want < %d", peakCells, peakTokens, peak)
	}

	// Unregister the rest and verify the tables remain compacted below the shrink threshold.
	for i := peak - keep; i < peak; i++ {
		if !fr.Unregister(nil, toks[i]) {
			t.Fatalf("Unregister(%d) = false, want true", i)
		}
	}
	cells, tokens, tokenCleanups, peakCells, peakTokens = engine.FinalizationRegistryStats(fr)
	if cells != 0 || tokens != 0 || tokenCleanups != 0 {
		t.Errorf("after full unregister: cells=%d tokens=%d tokenCleanups=%d, want all 0", cells, tokens, tokenCleanups)
	}
	if peakCells >= 64 || peakTokens >= 64 {
		t.Errorf("after full unregister: peakCells=%d peakTokens=%d, want < 64", peakCells, peakTokens)
	}

	// Draining a large burst of dead cells must release the oversized backing array.
	if got := engine.DrainFinalizationBurst(2048); got != 0 {
		t.Errorf("FinalizationQueueDeadCap after burst drain = %d, want 0", got)
	}

	runtime.KeepAlive(target)
	runtime.KeepAlive(toks)
	runtime.KeepAlive(frObj)
}

func TestFinalizationRegistryDiscardStopsCleanups(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	cb := cx.NewFunction("cb", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		return heap.Undefined
	})
	frObj := cx.NewFinalizationRegistryObject(cx.Intrinsic(heap.IntrinsicObjectPrototype), cb.Object())
	fr := engine.FinalizationRegistryData(heap.ObjectValue(frObj))
	if fr == nil {
		t.Fatal("FinalizationRegistryData returned nil")
	}

	target := cx.NewPlainObject()
	tok := cx.NewPlainObject()
	fr.Register(nil, target, heap.Number(1), tok)

	if got := engine.FinalizationQueueActiveRegistries(cx); got != 1 {
		t.Fatalf("active registries before discard = %d, want 1", got)
	}

	engine.DiscardAgent(cx)

	if got := engine.FinalizationQueueActiveRegistries(cx); got != 0 {
		t.Errorf("active registries after discard = %d, want 0", got)
	}
	_, _, tokenCleanups, _, _ := engine.FinalizationRegistryStats(fr)
	if tokenCleanups != 0 {
		t.Errorf("tokenCleanups after discard = %d, want 0", tokenCleanups)
	}

	// Dropping target and token after discard must not re-populate the queue or panic.
	target = heap.Undefined
	tok = heap.Undefined
	for range 5 {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if got := engine.FinalizationQueueDeadCap(cx); got != 0 {
		t.Errorf("FinalizationQueueDeadCap after discard and GC = %d, want 0", got)
	}
	runtime.KeepAlive(frObj)
}

func TestEvaluatedModuleReleasesBodyAndFn(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "Sync",
			src:  `const _unused = "` + strings.Repeat("A", 1<<14) + `".length; export function f() { return 42; }`,
		},
		{
			name: "TLA",
			src:  `await Promise.resolve(); const _unused = "` + strings.Repeat("B", 1<<14) + `".length; export function f() { return 42; }`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)

			m, err := cx.ParseModule(nil, "mod.mjs", tc.src, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Link(); err != nil {
				t.Fatal(err)
			}
			bodyWeak, fnWeak := engine.WeakModuleBodyAndFn(m)
			if bodyWeak.Value() == nil || fnWeak.Value() == nil {
				t.Fatal("linked module missing body or fn before evaluation")
			}

			p, err := m.Evaluate()
			if err != nil {
				t.Fatal(err)
			}
			for {
				ran, err := cx.RunJobs()
				if err != nil {
					t.Fatal(err)
				}
				if !ran {
					break
				}
			}
			if st, _ := engine.PromiseStateOf(p); st != engine.PromiseFulfilled {
				t.Fatalf("module promise state = %v, want fulfilled", st)
			}

			for range 20 {
				runtime.GC()
				if bodyWeak.Value() == nil && fnWeak.Value() == nil {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if bodyWeak.Value() != nil {
				t.Error("evaluated module still retains m.body")
			}
			if fnWeak.Value() != nil {
				t.Error("evaluated module still retains m.fn")
			}

			// Verify exported function still works after m.body and m.fn are cleared.
			ns, err := m.GetModuleNamespace()
			if err != nil {
				t.Fatal(err)
			}
			fnVal := cx.Get(ns.Object(), heap.NamedKey(cx.Intern("f")))
			got := cx.Call(fnVal.Object(), heap.Undefined)
			if got.Number() != 42 {
				t.Errorf("f() = %v, want 42", got)
			}
			runtime.KeepAlive(m)
		})
	}
}

func TestSettledPromiseResolveFunctionReleasesPromiseAndResult(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	var weakBig weak.Pointer[heap.Object]
	cx.Define(heap.RealmGlobal(engine.RealmPartOf(cx)), cx.Intern("makeBig"), cx.NewFunction("makeBig", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		o := cx.NewPlainObject()
		weakBig = weak.Make(o.Object())
		return o
	}), heap.FlagsData)

	evalHelperTestScript(t, cx, "resolve_keep.js", `
		var keep;
		new Promise(r => {
			keep = r;
			r(makeBig());
		});
	`)
	if weakBig.Value() == nil {
		t.Fatal("makeBig did not run")
	}

	for range 20 {
		runtime.GC()
		if weakBig.Value() == nil {
			break
		}
	}
	if weakBig.Value() != nil {
		t.Error("retained Promise resolve function still pins the settled Promise and its result")
	}

	// Calling keep again must remain a no-op.
	evalHelperTestScript(t, cx, "resolve_again.js", `keep(123);`)
	runtime.KeepAlive(cx)
}

func TestPromiseCombinatorShortCircuitReleasesValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "Promise.all",
			src: `
				var never = new Promise(() => {});
				Promise.all([Promise.resolve(makeBig()), never, Promise.reject("boom")]).catch(() => {});
			`,
		},
		{
			name: "Promise.all retained reject",
			src: `
				var keep;
				function C(executor) { return new Promise(executor); }
				C.resolve = x => x;
				Promise.all.call(C, [
					{then(resolve) { resolve(makeBig()); }},
					{then(resolve, reject) { keep = reject; }}
				]);
			`,
		},
		{
			name: "Promise.allKeyed",
			src: `
				var never = new Promise(() => {});
				Promise.allKeyed({ a: Promise.resolve(makeBig()), b: never, c: Promise.reject("boom") }).catch(() => {});
			`,
		},
		{
			name: "Promise.any",
			src: `
				var never = new Promise(() => {});
				Promise.any([Promise.reject(makeBig()), never, Promise.resolve("ok")]);
			`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)

			var weakBig weak.Pointer[heap.Object]
			cx.Define(heap.RealmGlobal(engine.RealmPartOf(cx)), cx.Intern("makeBig"), cx.NewFunction("makeBig", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				o := cx.NewPlainObject()
				weakBig = weak.Make(o.Object())
				return o
			}), heap.FlagsData)

			evalHelperTestScript(t, cx, "combinator.js", tc.src)
			for {
				ran, err := cx.RunJobs()
				if err != nil {
					t.Fatal(err)
				}
				if !ran {
					break
				}
			}

			for range 20 {
				runtime.GC()
				if weakBig.Value() == nil {
					break
				}
			}
			if weakBig.Value() != nil {
				t.Errorf("%s short-circuit still retains settled element value via pending promise reaction", tc.name)
			}
			runtime.KeepAlive(cx)
		})
	}
}

func TestFinalizationQueueRegistriesShrink(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	cb := cx.NewFunction("cb", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		return heap.Undefined
	})
	const count = 128
	func() {
		regs := make([]*heap.Object, count)
		for i := range regs {
			regs[i] = cx.NewFinalizationRegistryObject(cx.Intrinsic(heap.IntrinsicObjectPrototype), cb.Object())
		}
		if got := engine.FinalizationQueueActiveRegistries(cx); got != count {
			t.Fatalf("active registries = %d, want %d", got, count)
		}
		runtime.KeepAlive(regs)
	}()

	for range 40 {
		runtime.GC()
		if engine.FinalizationQueueActiveRegistries(cx) == 0 && engine.FinalizationQueueRegistriesPeak(cx) == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := engine.FinalizationQueueActiveRegistries(cx); got != 0 {
		t.Errorf("active registries after GC = %d, want 0", got)
	}
	if peak := engine.FinalizationQueueRegistriesPeak(cx); peak >= 64 {
		t.Errorf("registriesPeak after GC = %d, want < 64", peak)
	}
}

func TestInternedShortKeysReclaimedAfterGCAndIdleEval(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	evalHelperTestScript(t, cx, "keys.js", `
		(() => {
			const o = {};
			for (let i = 0; i < 200000; i++) {
				o["k" + i] = i;
			}
		})();
	`)
	weakKey := weak.Make(cx.Intern("k199999"))

	// Two GC + top-level evaluation cycles: first demotes strong -> weak, second sweeps and shrinks.
	for range 10 {
		runtime.GC()
		evalHelperTestScript(t, cx, "noop.js", `1 + 1`)
		if weakKey.Value() == nil {
			break
		}
	}
	if weakKey.Value() != nil {
		t.Error("interned short key was not demoted and reclaimed after GC + idle top-level eval")
	}
}

func TestAtomicsWaitAsyncOrphanPrunedInLoops(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "syncLoop",
			src: `
				for (let i = 0; i < 200; i++) {
					const sab = new SharedArrayBuffer(16);
					Atomics.waitAsync(new Int32Array(sab), 0, 0);
					if (i % 20 === 19) hostGC();
				}
			`,
		},
		{
			name: "microtaskLoop",
			src: `
				let i = 0;
				function step() {
					if (i >= 200) return;
					const sab = new SharedArrayBuffer(16);
					Atomics.waitAsync(new Int32Array(sab), 0, 0);
					i++;
					if (i % 20 === 0) hostGC();
					Promise.resolve().then(step);
				}
				Promise.resolve().then(step);
			`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)

			var maxWaiters int
			cx.Define(heap.RealmGlobal(engine.RealmPartOf(cx)), cx.Intern("hostGC"), cx.NewFunction("hostGC", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				runtime.GC()
				time.Sleep(time.Millisecond)
				allLen, _, _, _, _ := engine.AsyncWaitersStats(cx)
				if allLen > maxWaiters {
					maxWaiters = allLen
				}
				return heap.Undefined
			}), heap.FlagsData)

			evalHelperTestScript(t, cx, "waiters.js", tc.src)
			for {
				ran, err := cx.RunJobs()
				if err != nil {
					t.Fatal(err)
				}
				if !ran {
					break
				}
			}
			// Final GC + RunJobs to confirm all orphan waiters are reclaimed.
			for range 10 {
				runtime.GC()
				time.Sleep(time.Millisecond)
				_, _ = cx.RunJobs()
				allLen, _, _, _, _ := engine.AsyncWaitersStats(cx)
				if allLen == 0 {
					break
				}
			}
			allLen, _, _, _, _ := engine.AsyncWaitersStats(cx)
			if maxWaiters >= 150 {
				t.Errorf("%s: peak waiters during loop = %d, want bounded (< 150)", tc.name, maxWaiters)
			}
			if allLen != 0 {
				t.Errorf("%s: waiters remaining after loop and GC = %d, want 0", tc.name, allLen)
			}
		})
	}
}

func TestFinalizationRegistryMicrotaskCheckpoint(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	evalHelperTestScript(t, cx, "fr-microtask.js", `
		var log = [];
		var fr = new FinalizationRegistry(function(held) {
			log.push("cleanup:" + held);
			Promise.resolve().then(function() {
				log.push("micro:" + held);
			});
		});
		(function() {
			fr.register({}, "a");
			fr.register({}, "b");
		})();
	`)
	for range 20 {
		runtime.GC()
		time.Sleep(time.Millisecond)
		if _, err := cx.RunJobs(); err != nil {
			t.Fatal(err)
		}
		v := evalHelperTestScript(t, cx, "check.js", `log.length`)
		if v.Number() >= 4 {
			break
		}
	}
	got := string(cx.ToString(evalHelperTestScript(t, cx, "join.js", `log.join(",")`)))
	if got != "cleanup:a,micro:a,cleanup:b,micro:b" && got != "cleanup:b,micro:b,cleanup:a,micro:a" {
		t.Errorf("log = %q, want microtask to drain between cleanup callbacks", got)
	}
}

func TestLoadImportedModuleReentrantMismatch(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	m1 := cx.CreateDefaultExportSyntheticModule(heap.Number(1), nil)
	m2 := cx.CreateDefaultExportSyntheticModule(heap.Number(2), nil)

	var mainMod *engine.Module
	var err error
	mainMod, err = cx.ParseModule(nil, "main.mjs", `import { default as x } from "dep";`, nil)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	cx.SetHostLoadImportedModule(func(cx *engine.ExecutionContext, referrer *engine.Module, _ string, _ *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
		calls++
		if calls == 1 {
			// Reentrantly link mainMod so ref.loaded["dep"] is populated with m1 before
			// the outer call returns m2.
			if err := mainMod.Link(); err != nil {
				return nil, err
			}
			return m2, nil
		}
		return m1, nil
	})
	err = mainMod.Link()
	if err == nil {
		t.Fatal("Link succeeded when reentrant loader returned a different module, want TypeError")
	}
}

func TestDeferredNamespaceEvaluatedReadZeroAlloc(t *testing.T) {
	if engine.ValidateExec {
		t.Skip("validation checks allocate")
	}
	for _, tc := range []struct {
		name      string
		synthetic bool
	}{
		{
			name:      "SourceText",
			synthetic: false,
		},
		{
			name:      "Synthetic",
			synthetic: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)

			var dep *engine.Module
			var err error
			if tc.synthetic {
				dep = cx.CreateDefaultExportSyntheticModule(heap.Number(42), nil)
			} else {
				dep, err = cx.ParseModule(nil, "dep.mjs", `export default 42;`, nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			cx.SetHostLoadImportedModule(func(_ *engine.ExecutionContext, _ *engine.Module, _ string, _ *engine.ExecutionContext, _ engine.ModuleRequest) (*engine.Module, error) {
				return dep, nil
			})
			mainMod, err := cx.ParseModule(nil, "main.mjs", `
				import defer * as ns from "dep";
				globalThis.read = () => ns.default;
			`, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := mainMod.Evaluate(); err != nil {
				t.Fatal(err)
			}
			readFn := cx.Get(heap.RealmGlobal(engine.RealmPartOf(cx)), heap.NamedKey(cx.Intern("read"))).Object()
			// First call evaluates the deferred module.
			if got := cx.Call(readFn, heap.Undefined); got.Number() != 42 {
				t.Fatalf("first read = %v, want 42", got)
			}
			if allocs := testing.AllocsPerRun(50, func() {
				if got := cx.Call(readFn, heap.Undefined); got.Number() != 42 {
					t.Fatalf("read = %v, want 42", got)
				}
			}); allocs != 0 {
				t.Errorf("evaluated deferred namespace read allocated %v times, want 0", allocs)
			}
		})
	}
}

func TestTruncateElementsReleasesBackingAtQuarter(t *testing.T) {
	cx := newTestContext(t)
	const size = 4 * (heap.PollChunk + 1)
	elems := make([]heap.Value, size)
	backing := weak.Make(&elems[0])
	a := cx.NewArray(elems)
	heap.PollerTruncateElements(engine.PollerOf(cx), a, size/2)
	heap.PollerTruncateElements(engine.PollerOf(cx), a, size/4)
	runtime.GC()
	if backing.Value() != nil {
		t.Error("successive truncations retained the original element storage")
	}
	runtime.KeepAlive(a)
}

func TestCachedFunctionReleasesInheritedValue(t *testing.T) {
	cx := newTestContext(t)
	v := evalHelperTestScript(t, cx, "holder.js", `
		(() => {
			const value = {};
			new Function("o", "return (() => o.x)()")(Object.create({x: value}));
			return value;
		})()
	`)
	wp := weak.Make(v.Object())
	runtime.GC()
	evalHelperTestScript(t, cx, "idle.js", "0")
	if engine.FuncCacheLen(cx) != 1 {
		t.Fatal("expected the dynamic function to remain cached")
	}
	for range 10 {
		runtime.GC()
		if wp.Value() == nil {
			break
		}
	}
	if wp.Value() != nil {
		t.Error("cached nested function retained inherited value")
	}
	runtime.KeepAlive(cx)
}

func TestReusedResolvingFunctionsPruneDeadCombinators(t *testing.T) {
	cx := newTestContext(t)
	reject := evalHelperTestScript(t, cx, "pair.js", `
		const pair = Promise.withResolvers();
		function C(executor) {
			executor(pair.resolve, pair.reject);
			return pair.promise;
		}
		C.resolve = x => x;
		function run() {
			Promise.all.call(C, [
				{then(resolve) { resolve({}); }},
				{then() {}}
			]);
		}
		pair.reject
	`)
	for range 8 {
		evalHelperTestScript(t, cx, "reuse.js", "run()")
		runtime.GC()
	}
	if got := engine.CombinatorCount(reject); got > 2 {
		t.Errorf("reused pair kept %d hooks after collection", got)
	}
	runtime.KeepAlive(cx)
}
