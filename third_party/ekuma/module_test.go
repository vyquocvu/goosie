// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hajimehoshi/ekuma"
)

// memoryModules loads the modules of sources by name, ignoring the referrer, and keeps one
// record per name. loads counts the calls of the loader for each name.
type memoryModules struct {
	vm      *ekuma.VM
	sources map[string]string
	modules map[string]*ekuma.Module
	loads   map[string]int
}

func newMemoryModules(vm *ekuma.VM, sources map[string]string) *memoryModules {
	l := &memoryModules{
		vm:      vm,
		sources: sources,
		modules: map[string]*ekuma.Module{},
		loads:   map[string]int{},
	}
	vm.SetModuleLoader(l.load)
	return l
}

func (l *memoryModules) load(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
	specifier := req.Specifier
	l.loads[specifier]++
	if m, ok := l.modules[specifier]; ok {
		return m, nil
	}
	src, ok := l.sources[specifier]
	if !ok {
		return nil, fmt.Errorf("no module %q", specifier)
	}
	m, err := l.vm.ParseModule(ctx, specifier, src)
	if err != nil {
		return nil, err
	}
	l.modules[specifier] = m
	return m, nil
}

func (l *memoryModules) evaluate(t *testing.T, name string) ekuma.Value {
	t.Helper()
	m, err := l.load(t.Context(), ekuma.ModuleRequest{
		Specifier: name,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	return p
}

// run runs the module name and returns the value of the global variable result
// after the evaluation completed.
func (l *memoryModules) run(t *testing.T, name string) ekuma.Value {
	t.Helper()
	p := l.evaluate(t, name)
	if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
		t.Fatalf("the evaluation is %v: %v", st, r)
	}
	v, err := l.vm.Global().Get(t.Context(), "result")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestModules(t *testing.T) {
	tests := []struct {
		name    string
		sources map[string]string
		want    string
	}{
		{
			// An import is a live binding: it sees the later assignments of the exporter.
			name: "live binding",
			sources: map[string]string{
				"main": `import { count, increment } from "counter";
					const seen = [count];
					increment();
					seen.push(count);
					globalThis.result = seen.join();`,
				"counter": `export let count = 0;
					export function increment() { count++; }`,
			},
			want: "0,1",
		},
		{
			name: "assignment before an exported const is initialized",
			sources: map[string]string{
				"main": `import { value as alias } from "main";
					const errors = [];
					for (const assign of [() => alias = 1, () => eval("alias = 1"), () => value = 1]) {
						try { assign(); } catch (e) { errors.push(e.constructor.name); }
					}
					export const value = 2;
					globalThis.result = errors.join();`,
			},
			want: "TypeError,TypeError,ReferenceError",
		},
		{
			// a finished its asynchronous evaluation as a dependency of c before import()
			// asks to evaluate it.
			name: "import of an asynchronous module evaluated as a dependency",
			sources: map[string]string{
				"main": `import "c";
					globalThis.result = String((await import("a")).x);`,
				"c": `import "a";`,
				"a": `export let x = 1; await null; x = 2;`,
			},
			want: "2",
		},
		{
			// b runs first and calls a function of a before a's body ran: the function was
			// instantiated when a was linked.
			name: "cycle with a hoisted function",
			sources: map[string]string{
				"a": `import { fromB } from "b";
					export function greet(s) { return "hello " + s; }
					globalThis.result = fromB;`,
				"b": `import { greet } from "a";
					export const fromB = greet("b");`,
			},
			want: "hello b",
		},
		{
			name: "cycle with an exported deferred namespace",
			sources: map[string]string{
				"main": `import { ns, read } from "a";
					const fromB = read();
					globalThis.result = [ns === fromB, globalThis.runs ?? 0, fromB.x, ns.x, globalThis.runs].join();`,
				"a": `import { read } from "b";
					import defer * as ns from "dep";
					export { ns, read };`,
				"b": `import { ns } from "a";
					export function read() { return ns; }`,
				"dep": `globalThis.runs = (globalThis.runs ?? 0) + 1;
					export const x = 42;`,
			},
			want: "true,0,42,42,1",
		},
		{
			// A module that two modules import, and that a dynamic import loads again,
			// runs once, and all of them see the same namespace object.
			name: "identity",
			sources: map[string]string{
				"main": `import * as ns from "shared";
					import "other";
					globalThis.result = import("shared").then(ns2 =>
						[globalThis.runs, ns === ns2, ns === globalThis.fromOther].join());`,
				"other": `import * as ns from "shared";
					globalThis.fromOther = ns;`,
				"shared": `globalThis.runs = (globalThis.runs ?? 0) + 1;`,
			},
			want: "1,true,true",
		},
		{
			// The decorators of an exported class may precede or follow export.
			name: "decorated exports",
			sources: map[string]string{
				"main": `import D, { A, B } from "dep";
					globalThis.result = [A.tag, B.tag, D.tag].join();`,
				"dep": `function tag(v, c) { v.tag = c.name; }
					@tag export class A {}
					export @tag class B {}
					export default @tag class {}`,
			},
			want: "A,B,default",
		},
		{
			// The modules of a dynamic import evaluate after the importing module.
			name: "dynamic import",
			sources: map[string]string{
				"main": `const log = globalThis.log = [];
					const p = import("dep").then(ns => log.push(ns.default));
					log.push("main");
					globalThis.result = p.then(() => log.join());`,
				"dep": `export default "dep";`,
			},
			want: "main,dep",
		},
		{
			// Modules that become ready together evaluate in the order in which they started to
			// wait, including q1 and q2, which wait for leaf only through p1 and p2.
			name: "asynchronous evaluation order",
			sources: map[string]string{
				"main": `import "p1"; import "p2"; import "q1"; import "q2";
					globalThis.result = log.join();`,
				"p1": `import "leaf"; log.push("p1");`,
				"p2": `import "leaf"; log.push("p2");`,
				"q1": `import "p1"; log.push("q1");`,
				"q2": `import "p2"; log.push("q2");`,
				"leaf": `globalThis.log = [];
					await null;`,
			},
			want: "p1,p2,q1,q2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			l := newMemoryModules(&vm, tt.sources)
			names := []string{"main", "a"}
			name := names[0]
			if _, ok := tt.sources[name]; !ok {
				name = names[1]
			}
			v := l.run(t, name)
			if v.Type() == ekuma.TypeObject {
				// A promise of the result.
				var got ekuma.Value
				f := vm.FuncOf("", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
					got = args[0]
					return nil, nil
				})
				if _, err := v.Call(t.Context(), "then", f); err != nil {
					t.Fatal(err)
				}
				v = got
			}
			if got := v.String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestModuleLoadedOnce checks that the loader is asked once for a request of a referrer
// that loaded.
func TestModuleLoadedOnce(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"main": `globalThis.result = Promise.all([import("dep"), import("dep")]).then(([a, b]) => a === b);`,
		"dep":  `export {};`,
	})
	v := l.run(t, "main")
	var same ekuma.Value
	f := vm.FuncOf("", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		same = args[0]
		return nil, nil
	})
	if _, err := v.Call(t.Context(), "then", f); err != nil {
		t.Fatal(err)
	}
	if !same.Truthy() {
		t.Errorf("the two imports gave different namespace objects")
	}
	if got := l.loads["dep"]; got != 1 {
		t.Errorf("the loader was called %d times for dep, want 1", got)
	}
}

func TestDynamicImportAttributeGetterDeletesNextProperty(t *testing.T) {
	var vm ekuma.VM
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if got := req.Attributes; len(got) != 1 || got["type"] != "json" {
			t.Errorf("loader attributes = %v, want only type=json", got)
		}
		return vm.ParseJSONModule(t.Context(), req.Specifier, `"loaded"`)
	})
	p, err := runScript(t.Context(), &vm, "main", `
		import("data.json", { with: {
			get type() { delete this.extra; return "json"; },
			extra: "unused",
		} }).then(ns => ns.default)`)
	if err != nil {
		t.Fatal(err)
	}
	if st, v := p.PromiseState(); st != ekuma.PromiseFulfilled || v.String() != "loaded" {
		t.Errorf("import result = %v with %v, want fulfilled with loaded", st, v)
	}
}

// TestDynamicImportLoadError checks that an error of the loader rejects the promise of a
// dynamic import with the thrown value, and that a later import asks the loader again.
func TestDynamicImportLoadError(t *testing.T) {
	var vm ekuma.VM
	thrown, err := runScript(t.Context(), &vm, "thrown", `({})`)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		calls++
		return nil, &ekuma.ScriptError{Value: thrown}
	})
	if err := vm.Global().Set(t.Context(), "thrown", thrown); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(t.Context(), &vm, "main", `
		var result = [];
		import("missing").catch(e => result.push(e === thrown));
		import("missing").catch(e => result.push(e === thrown));`); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "check", `result.join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if calls != 2 {
		t.Errorf("the loader was called %d times, want 2", calls)
	}
}

// TestModuleReferrer checks that the loader gets the name of the script or module that
// contains the import, including from eval code and from a function made by Function.
func TestModuleReferrer(t *testing.T) {
	var vm ekuma.VM
	var referrers []string
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		referrers = append(referrers, req.ReferrerName+":"+req.Specifier)
		if req.Specifier == "mod" {
			return vm.ParseModule(t.Context(), "mod", `import("fromModule"); eval('import("fromEval")');`)
		}
		return nil, errors.New("no module")
	})
	if _, err := runScript(t.Context(), &vm, "script", `
		import("mod");
		(0, eval)('import("fromIndirectEval")');
		Function('import("fromFunction")')();`); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"script:mod",
		"script:fromIndirectEval",
		"script:fromFunction",
		"mod:fromModule",
		"mod:fromEval",
	}
	if fmt.Sprint(referrers) != fmt.Sprint(want) {
		t.Errorf("got %q, want %q", referrers, want)
	}
}

func TestAsyncGeneratorReturnReferrer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string
	}{
		{
			name:  "queued",
			start: "it.next()",
		},
		{
			name:  "suspended yield",
			start: "await it.next()",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			// The bound constructor captures the active module when PromiseResolve reads then.
			l := newMemoryModules(&vm, map[string]string{
				"generator": `export async function* gen() { yield 0 }`,
				"caller": `import {gen} from "generator";
					const it = gen();
					` + tc.start + `;
					await it.return(Object.defineProperty({}, "then", {
						get: Function.bind(null, "resolve", 'resolve(import("probe"))')
					}))`,
				"probe": "",
			})
			var referrer string
			vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				if req.Specifier == "probe" {
					referrer = req.ReferrerName
				}
				return l.load(ctx, req)
			})
			if state, reason := l.evaluate(t, "caller").PromiseState(); state != ekuma.PromiseFulfilled {
				t.Errorf("caller = %v, %v, want fulfilled", state, reason)
			}
			if referrer != "generator" {
				t.Errorf("import referrer = %q, want generator", referrer)
			}
		})
	}
}

// TestShadowRealmImportValue checks that each ShadowRealm loads a module for itself, once,
// in its own realm.
func TestShadowRealmImportValue(t *testing.T) {
	var vm ekuma.VM
	realms := map[*ekuma.Realm]bool{}
	calls := 0
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		calls++
		if req.Realm == vm.InitialRealm() {
			t.Errorf("the request of a ShadowRealm has the initial realm")
		}
		realms[req.Realm] = true
		return req.Realm.ParseModule(t.Context(), req.Specifier, `globalThis.count = (globalThis.count ?? 0) + 1; export const count = globalThis.count;`)
	})
	if _, err := runScript(t.Context(), &vm, "main", `
		var result;
		const a = new ShadowRealm(), b = new ShadowRealm();
		Promise.all([a.importValue("mod", "count"), a.importValue("mod", "count"), b.importValue("mod", "count")]).then(v => result = v.join());`); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "check", `result`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1,1,1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if calls != 2 {
		t.Errorf("the loader was called %d times, want 2", calls)
	}
	if len(realms) != 2 {
		t.Errorf("the requests had %d realms, want 2", len(realms))
	}
}

func TestShadowRealmModuleRealmIsolation(t *testing.T) {
	t.Run("OuterModuleInImportValue", func(t *testing.T) {
		var vm ekuma.VM
		outerMod, err := vm.ParseModule(t.Context(), "outer.mjs", `export const secret = 42;`)
		if err != nil {
			t.Fatal(err)
		}
		var calls int
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			calls++
			if calls == 1 {
				return outerMod, nil
			}
			return req.Realm.ParseModule(ctx, req.Specifier, `export const secret = 99;`)
		})
		v, err := runScript(t.Context(), &vm, "main", `
			var first, second;
			const sr = new ShadowRealm();
			sr.importValue("mod", "secret").then(
				() => { first = "resolved"; },
				e => { first = e.name; },
			).then(() => sr.importValue("mod", "secret")).then(
				v => { second = v; },
				e => { second = e.name; },
			);
		`)
		if err != nil {
			t.Fatal(err)
		}
		_ = v
		got, err := runScript(t.Context(), &vm, "check", `first + ":" + second`)
		if err != nil {
			t.Fatal(err)
		}
		// First import rejects with TypeError and is not cached, so the second attempt succeeds.
		if got.String() != "TypeError:99" {
			t.Errorf("got %q, want %q", got.String(), "TypeError:99")
		}
	})

	t.Run("OuterModuleInShadowDynamicImport", func(t *testing.T) {
		var vm ekuma.VM
		outerMod, err := vm.ParseModule(t.Context(), "outer.mjs", `export const x = 1;`)
		if err != nil {
			t.Fatal(err)
		}
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			if req.Specifier == "outer" {
				return outerMod, nil
			}
			return req.Realm.ParseModule(ctx, req.Specifier, `
				export function run() {
					return import("outer").then(() => "resolved", e => e.name);
				}
			`)
		})
		if _, err := runScript(t.Context(), &vm, "main", `
			var result;
			const sr = new ShadowRealm();
			sr.importValue("entry", "run").then(fn => {
				// fn returns a Promise (non-callable object) inside ShadowRealm, so unwrap via callback.
				return sr.evaluate(`+"`(cb) => import('outer').then(() => cb('resolved'), e => cb(e.name))`"+`)((r) => { result = r; });
			});
		`); err != nil {
			t.Fatal(err)
		}
		got, err := runScript(t.Context(), &vm, "check", `result`)
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "TypeError" {
			t.Errorf("got %q, want %q", got.String(), "TypeError")
		}
	})

	t.Run("ShadowModuleInOuterImport", func(t *testing.T) {
		var vm ekuma.VM
		var shadowMod *ekuma.Module
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			if req.Specifier == "seed" {
				m, err := req.Realm.ParseModule(ctx, "seed.mjs", `export const ok = 1;`)
				if err != nil {
					return nil, err
				}
				shadowMod = m
				return m, nil
			}
			return shadowMod, nil
		})
		if _, err := runScript(t.Context(), &vm, "main", `
			var result;
			const sr = new ShadowRealm();
			sr.importValue("seed", "ok").then(() => import("leak")).then(
				() => { result = "resolved"; },
				e => { result = e.name; },
			);
		`); err != nil {
			t.Fatal(err)
		}
		got, err := runScript(t.Context(), &vm, "check", `result`)
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "TypeError" {
			t.Errorf("got %q, want %q", got.String(), "TypeError")
		}
	})
}

func TestShadowRealmImportThenableNamespace(t *testing.T) {
	var vm ekuma.VM
	vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		src := `
			export const x = 42;
			export function then(resolve) { resolve(null); }
		`
		if req.Specifier == "getter" {
			src = `
				export const x = 7;
				export function then(resolve) {
					resolve({ get x() { throw globalThis; } });
				}
			`
		}
		return req.Realm.ParseModule(ctx, req.Specifier, src)
	})
	p, err := runScript(t.Context(), &vm, "main", `
		const r = new ShadowRealm();
		Promise.all([
			r.importValue("primitive", "x"),
			r.importValue("getter", "x"),
			r.importValue("primitive", "then").then(f => {
				let result;
				f(v => { result = v; });
				return f instanceof Function && f.name === "then" && result === null;
			}),
			r.importValue("primitive", "missing").catch(e => e instanceof TypeError),
			import("primitive").then(v => v === null)
		]).then(values => values.join());
	`)
	if err != nil {
		t.Fatal(err)
	}
	if state, result := p.PromiseState(); state != ekuma.PromiseFulfilled || result.String() != "42,7,true,true,true" {
		t.Errorf("imports = %v, %v, want fulfilled with 42,7,true,true,true", state, result)
	}
}

func TestModuleLoaderJobBoundary(t *testing.T) {
	loaderErr := errors.New("loader failed")
	var vm ekuma.VM
	var reported bool
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		reported = true
	})
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		_, err := runScript(t.Context(), &vm, "loader", `Promise.reject("loader");`)
		if err != nil {
			t.Fatal(err)
		}
		if reported {
			t.Error("jobs ran inside the module loader")
		}
		return nil, loaderErr
	})
	m, err := vm.ParseModule(t.Context(), "main", `import "dep";`)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.LoadRequestedModules(t.Context()); !errors.Is(err, loaderErr) {
		t.Errorf("LoadRequestedModules: got %v, want the loader error", err)
	}
	if !reported {
		t.Error("jobs did not run after the module loader failed")
	}
}

func TestInternalErrorModule(t *testing.T) {
	var vm ekuma.VM
	cause := errors.New("broken data")
	if err := vm.Global().Set(t.Context(), "fail", ekuma.InternalFailureFunc(&vm, cause)); err != nil {
		t.Fatal(err)
	}
	m, err := vm.ParseModule(t.Context(), "failure", `fail();`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Evaluate(t.Context()); !errors.Is(err, cause) {
		t.Errorf("Evaluate: %v, want cause", err)
	}
	checkUnusable(t, func() { m.Evaluate(t.Context()) })
}

// TestCancelModule checks that a context stops a module whose top level loops forever.
func TestCancelModule(t *testing.T) {
	errStop := errors.New("stop")
	for _, src := range []string{
		`for (;;) {}`,
		`await null; for (;;) {}`,
	} {
		for _, cause := range []error{context.DeadlineExceeded, errStop} {
			var vm ekuma.VM
			m, err := vm.ParseModule(t.Context(), "endless", src)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
			if _, err := m.Evaluate(ctx); !errors.Is(err, cause) {
				t.Errorf("%s: got %v, want %v", src, err, cause)
			}
			cancel()
			checkUnusable(t, func() { m.Evaluate(t.Context()) })
		}
	}
}

// TestModuleSteps checks that the steps of a module can be taken in any order and again.
func TestModuleSteps(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"dep": `export let v = "dep";`,
	})
	m, err := vm.ParseModule(t.Context(), "main", `export { v } from "dep";`)
	if err != nil {
		t.Fatal(err)
	}

	// Namespace loads and links m first.
	ns, err := m.Namespace(t.Context())
	if err != nil {
		t.Fatalf("Namespace: %v", err)
	}
	var ex *ekuma.ScriptError
	if _, err := ns.Get(t.Context(), "v"); !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "ReferenceError") {
		t.Errorf("reading an export before the evaluation: got %v, want a ReferenceError", err)
	}
	if err := m.LoadRequestedModules(t.Context()); err != nil {
		t.Errorf("LoadRequestedModules: %v", err)
	}
	if err := m.Link(t.Context()); err != nil {
		t.Errorf("Link: %v", err)
	}
	p, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if st, _ := p.PromiseState(); st != ekuma.PromiseFulfilled {
		t.Errorf("got %v, want fulfilled", st)
	}
	p2, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !p2.Equal(p) {
		t.Errorf("a second Evaluate returned another promise")
	}
	if err := m.Link(t.Context()); err != nil {
		t.Errorf("Link after Evaluate: %v", err)
	}
	ns2, err := m.Namespace(t.Context())
	if err != nil {
		t.Fatalf("Namespace: %v", err)
	}
	if !ns2.Equal(ns) {
		t.Errorf("a second Namespace returned another object")
	}
	if v, err := ns.Get(t.Context(), "v"); err != nil || v.String() != "dep" {
		t.Errorf("got %v, %v, want dep", v, err)
	}
	if got := l.loads["dep"]; got != 1 {
		t.Errorf("the loader was called %d times for dep, want 1", got)
	}
}

// TestModuleEvaluationError checks that an exception of a module rejects the promise of
// Evaluate, and that evaluating the module again returns the same promise.
func TestModuleEvaluationError(t *testing.T) {
	var vm ekuma.VM
	m, err := vm.ParseModule(t.Context(), "main", `throw "thrown";`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if st, r := p.PromiseState(); st != ekuma.PromiseRejected || r.String() != "thrown" {
		t.Errorf("got %v with %v, want rejected with thrown", st, r)
	}
	p2, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !p2.Equal(p) {
		t.Errorf("a second Evaluate returned another promise")
	}
}

func TestDeferredModuleRejectionReporting(t *testing.T) {
	var vm ekuma.VM
	var reported []ekuma.Value
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		reported = append(reported, promise)
	})
	modules := newMemoryModules(&vm, map[string]string{
		"dep": `throw "deferred";`,
		"main": `import defer * as ns from "dep";
			try { ns.x; } catch (e) { globalThis.result = Promise.reject(e); }`,
	})
	want := modules.run(t, "main")
	if len(reported) != 1 || !reported[0].Equal(want) {
		t.Errorf("reported promises = %v, want only the promise created in catch", reported)
	}
}

// TestModuleLoaderErrors checks the error that each kind of error of the loader becomes.
func TestModuleLoaderErrors(t *testing.T) {
	var vm ekuma.VM
	thrown := vm.ValueOf(map[string]any{})
	tests := []struct {
		name string
		err  error

		// ctor is the constructor of the thrown value, or empty for thrown itself.
		ctor string
	}{
		{
			name: "ScriptError",
			err:  &ekuma.ScriptError{Value: thrown},
		},
		{
			name: "SyntaxError",
			err: &ekuma.SyntaxError{
				File:    "dep",
				Line:    1,
				Message: "bad",
			},
			ctor: "SyntaxError",
		},
		{
			name: "other",
			err:  errors.New("no module"),
			ctor: "Error",
		},
		{
			name: "no loader",
			ctor: "TypeError",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err != nil {
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					return nil, tt.err
				})
			} else {
				vm.SetModuleLoader(nil)
			}
			m, err := vm.ParseModule(t.Context(), "main", `import "dep";`)
			if err != nil {
				t.Fatal(err)
			}
			var ex *ekuma.ScriptError
			if err := m.LoadRequestedModules(t.Context()); !errors.As(err, &ex) {
				t.Fatalf("got %v, want a *ScriptError", err)
			}
			if tt.ctor == "" {
				if !ex.Value.Equal(thrown) {
					t.Errorf("got %v, want the value of the *ScriptError", ex.Value)
				}
				return
			}
			c, err := ex.Value.Get(t.Context(), "constructor")
			if err != nil {
				t.Fatal(err)
			}
			if n, err := c.Get(t.Context(), "name"); err != nil || n.String() != tt.ctor {
				t.Errorf("got an instance of %v, want %s", n, tt.ctor)
			}
		})
	}
}

func TestModuleLoaderSyntaxErrorColumn(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name    string
		se      *ekuma.SyntaxError
		wantMsg string
	}{
		{
			name: "with column",
			se: &ekuma.SyntaxError{
				File:    "dep.js",
				Line:    2,
				Column:  15,
				Message: "unexpected token",
			},
			wantMsg: "unexpected token (dep.js:2:15)",
		},
		{
			name: "without column",
			se: &ekuma.SyntaxError{
				File:    "dep.js",
				Line:    2,
				Message: "unexpected token",
			},
			wantMsg: "unexpected token (dep.js:2)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			vm.SetModuleLoader(func(_ context.Context, _ ekuma.ModuleRequest) (*ekuma.Module, error) {
				return nil, tc.se
			})
			m, err := vm.ParseModule(ctx, "main.js", `import "dep.js";`)
			if err != nil {
				t.Fatal(err)
			}
			err = m.LoadRequestedModules(ctx)
			ex, ok := errors.AsType[*ekuma.ScriptError](err)
			if !ok {
				t.Fatalf("got %v, want *ekuma.ScriptError", err)
			}
			msg, err := ex.Value.Get(ctx, "message")
			if err != nil {
				t.Fatal(err)
			}
			if got := msg.String(); got != tc.wantMsg {
				t.Errorf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestModuleLoaderErrorRealm(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	dep, err := r.ParseModule(t.Context(), "dep", `import "missing";`)
	if err != nil {
		t.Fatal(err)
	}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Specifier == "dep" {
			return dep, nil
		}
		return nil, errors.New("missing module")
	})
	if err := vm.Global().Set(t.Context(), "other", r.Global()); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `var reason; import("dep").catch(e => { reason = e; });`)
	if got := run(t, &vm, `Object.getPrototypeOf(reason) === other.Error.prototype`); got != "true" {
		t.Error("the loader error did not inherit from the importing module's Error.prototype")
	}
}

// TestModuleLinkRetry checks that a Link that failed can be taken again, and that an import
// that does not resolve is an error of Link.
func TestModuleLinkRetry(t *testing.T) {
	var vm ekuma.VM
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		return nil, errors.New("not yet")
	})
	m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep"; globalThis.result = v;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Link(t.Context()); err == nil {
		t.Fatal("Link succeeded with a failing loader")
	}
	var referrer *ekuma.Module
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		referrer = req.Referrer
		return vm.ParseModule(t.Context(), req.Specifier, `export const v = "linked";`)
	})
	p, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
		t.Errorf("got %v with %v, want fulfilled", st, r)
	}
	if referrer != m {
		t.Errorf("the Referrer of the request is not the importing module")
	}

	bad, err := vm.ParseModule(t.Context(), "bad", `import { missing } from "dep2";`)
	if err != nil {
		t.Fatal(err)
	}
	var ex *ekuma.ScriptError
	if err := bad.Link(t.Context()); !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "SyntaxError") {
		t.Errorf("got %v, want a SyntaxError", err)
	}
}

// TestModuleLoaderReentry checks that linking a module from inside the loader that loads it
// is an error rather than a recursion.
func TestModuleLoaderReentry(t *testing.T) {
	var vm ekuma.VM
	var reentryErr error
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		reentryErr = req.Referrer.Link(t.Context())
		return vm.ParseModule(t.Context(), req.Specifier, `export const v = 1;`)
	})
	m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep";`)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Link(t.Context()); err != nil {
		t.Errorf("Link: %v", err)
	}
	var ex *ekuma.ScriptError
	if !errors.As(reentryErr, &ex) || !isInstance(t, &vm, ex.Value, "TypeError") {
		t.Errorf("got %v from the re-entrant Link, want a TypeError", reentryErr)
	}
}

// TestModuleOfAnotherVM checks that a loader that returns a Module of another VM panics.
func TestModuleOfAnotherVM(t *testing.T) {
	var vm, other ekuma.VM
	dep := other.NewDefaultExportSyntheticModule("dep", ekuma.Undefined())
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		return dep, nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `import "dep";`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Errorf("LoadRequestedModules did not panic")
		}
	}()
	_ = m.LoadRequestedModules(t.Context())
}

// TestSyntheticModules checks the modules of NewDefaultExportSyntheticModule and ParseJSONModule.
func TestSyntheticModules(t *testing.T) {
	var vm ekuma.VM
	syn := vm.NewDefaultExportSyntheticModule("syn", vm.ValueOf("synthetic"))
	j, err := vm.ParseJSONModule(t.Context(), "data.json", `{"a": [1, 2]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := j.Name(), "data.json"; got != want {
		t.Errorf("got name %q, want %q", got, want)
	}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Attributes["type"] == "json" {
			return j, nil
		}
		return syn, nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `import s from "syn";
		import j from "data.json" with { type: "json" };
		globalThis.result = s + " " + j.a.join();`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Evaluate(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := vm.Global().Get(t.Context(), "result")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "synthetic 1,2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	var ex *ekuma.ScriptError
	if _, err := vm.ParseJSONModule(t.Context(), "bad.json", `{`); !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "SyntaxError") {
		t.Errorf("got %v, want a SyntaxError", err)
	}

	// Evaluating a synthetic or JSON module directly returns a fulfilled promise of its realm.
	for _, tc := range []struct {
		name string
		mod  *ekuma.Module
	}{
		{"synthetic", syn},
		{"json", j},
	} {
		p, err := tc.mod.Evaluate(t.Context())
		if err != nil {
			t.Fatalf("%s Evaluate: %v", tc.name, err)
		}
		if st, _ := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Errorf("%s Evaluate state = %v, want fulfilled", tc.name, st)
		}
		if !isInstance(t, &vm, p, "Promise") {
			t.Errorf("%s Evaluate returned promise from wrong realm", tc.name)
		}
	}
	other := vm.NewRealm()
	otherSyn := other.NewDefaultExportSyntheticModule("other-syn", other.ValueOf(1))
	otherJSON, err := other.ParseJSONModule(t.Context(), "other.json", `{"b": 2}`)
	if err != nil {
		t.Fatal(err)
	}
	otherPromiseCtor, err := other.Global().Get(t.Context(), "Promise")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		mod  *ekuma.Module
	}{
		{"other synthetic", otherSyn},
		{"other json", otherJSON},
	} {
		p, err := tc.mod.Evaluate(t.Context())
		if err != nil {
			t.Fatalf("%s Evaluate: %v", tc.name, err)
		}
		if st, _ := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Errorf("%s Evaluate state = %v, want fulfilled", tc.name, st)
		}
		if ok, err := p.InstanceOf(t.Context(), otherPromiseCtor); err != nil || !ok {
			t.Errorf("%s Evaluate promise instanceof other.Promise = %v, %v", tc.name, ok, err)
		}
	}
}

func TestSyntheticModuleNamedExports(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	exports := map[string]ekuma.Value{
		"answer":       r.ValueOf(42),
		"default":      r.ValueOf("default export"),
		"display-name": r.ValueOf("native"),
		"greet": r.FuncOf("greet", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			return "hello", nil
		}),
		"state": vm.ValueOf(map[string]any{}),
	}
	native := r.NewSyntheticModule("native", exports)
	exports["answer"] = r.ValueOf(-1)
	exports["extra"] = ekuma.Undefined()
	barrel, err := vm.ParseModule(t.Context(), "barrel", `export { state as alias } from "native";`)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]*ekuma.Module{
		"native": native,
		"barrel": barrel,
	}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		return modules[req.Specifier], nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `
		import d, { answer, greet, state, "display-name" as name } from "native";
		import * as ns from "native";
		import { alias } from "barrel";
		const dynamic = await import("native");
		export const values = [d, answer, greet(), name].join(",");
		export const keys = Object.keys(ns).join(",");
		export const same = state === dynamic.state && state === alias && ns === dynamic;
		export const sameRealm = state instanceof Object;
	`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if state, reason := p.PromiseState(); state != ekuma.PromiseFulfilled {
		t.Fatalf("Evaluate returned %v promise: %v", state, reason)
	}
	ns, err := m.Namespace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]any{
		"values":    "default export,42,hello,native",
		"keys":      "answer,default,display-name,greet,state",
		"same":      true,
		"sameRealm": true,
	} {
		v, err := ns.Get(t.Context(), name)
		if err != nil {
			t.Errorf("Get(%q): %v", name, err)
			continue
		}
		if !v.Equal(vm.ValueOf(want)) {
			t.Errorf("%s = %v, want %v", name, v, want)
		}
	}
}

func TestSyntheticModuleMissingExport(t *testing.T) {
	var vm ekuma.VM
	native := vm.NewSyntheticModule("native", map[string]ekuma.Value{
		"answer": vm.ValueOf(42),
	})
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return native, nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `import missing from "native";`)
	if err != nil {
		t.Fatal(err)
	}
	var ex *ekuma.ScriptError
	if err := m.Link(t.Context()); !errors.As(err, &ex) || !isInstance(t, &vm, ex.Value, "SyntaxError") {
		t.Errorf("Link error = %v, want a SyntaxError", err)
	}
}

func TestSyntheticModuleInvalidExportName(t *testing.T) {
	var vm ekuma.VM
	defer func() {
		if recover() == nil {
			t.Error("NewSyntheticModule accepted an invalid UTF-8 export name")
		}
	}()
	vm.NewSyntheticModule("native", map[string]ekuma.Value{
		"\xff": ekuma.Undefined(),
	})
}

func TestModuleLinkRealm(t *testing.T) {
	t.Run("direct Link in secondary realm", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()
		m, err := r.ParseModule(t.Context(), "m.js", `
			export function f() {}
			export const ok = (f instanceof Function);
		`)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Link(t.Context()); err != nil {
			t.Fatalf("Link: %v", err)
		}
		if _, err := m.Evaluate(t.Context()); err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		ns, err := m.Namespace(t.Context())
		if err != nil {
			t.Fatalf("Namespace: %v", err)
		}
		ok, err := ns.Get(t.Context(), "ok")
		if err != nil {
			t.Fatal(err)
		}
		if !ok.Bool() {
			t.Error("hoisted function in secondary realm module had wrong Function.prototype")
		}
	})

	t.Run("cross-realm import links dependency in its own realm", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()
		dep, err := r.ParseModule(t.Context(), "dep.js", `
			export function f() {}
			export const ok = (f instanceof Function);
		`)
		if err != nil {
			t.Fatal(err)
		}
		vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			return dep, nil
		})
		mainMod, err := vm.ParseModule(t.Context(), "main.js", `
			import { ok } from "dep.js";
			globalThis.ok = ok;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mainMod.Evaluate(t.Context()); err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		ok, err := vm.Global().Get(t.Context(), "ok")
		if err != nil {
			t.Fatal(err)
		}
		if !ok.Bool() {
			t.Error("cross-realm imported module linked hoisted function in importer's realm")
		}
	})
}

func TestModuleSource(t *testing.T) {
	var vm ekuma.VM
	src := ekuma.NewSourceModule(vm.InitialRealm(), "src", "TestModuleSource")
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		return src, nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `import source s from "src";
		const d = await import.source("src");
		globalThis.result = (s === d) + " " + Object.prototype.toString.call(s);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Evaluate(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := vm.Global().Get(t.Context(), "result")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true [object TestModuleSource]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestRealmModules checks that modules belong to their realms, and that the module loader is
// told the realm of each import.
func TestRealmModules(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	got := map[string]*ekuma.Realm{}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		got[req.ReferrerName+":"+req.Specifier] = req.Realm
		if req.Specifier == "data" {
			return req.Realm.ParseJSONModule(t.Context(), "data", `{}`)
		}
		return req.Realm.ParseModule(t.Context(), req.Specifier, `export default globalThis;`)
	})
	main, err := r.ParseModule(t.Context(), "main", `
		import g from "lib";
		import data from "data" with { type: "json" };
		export const ok = g === globalThis && Object.getPrototypeOf(data) === Object.prototype;
		export const dynamic = import("dyn");`)
	if err != nil {
		t.Fatalf("ParseModule: %v", err)
	}
	if _, err := main.Evaluate(t.Context()); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	ns, err := main.Namespace(t.Context())
	if err != nil {
		t.Fatalf("Namespace: %v", err)
	}
	if ok, err := ns.Get(t.Context(), "ok"); err != nil || !ok.Bool() {
		t.Errorf("the imports of a module of a realm do not belong to the realm: %v, %v", ok, err)
	}
	if _, err := runScript(t.Context(), &vm, "script", `import("fromDefault")`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	for k, want := range map[string]*ekuma.Realm{
		"main:lib":           r,
		"main:data":          r,
		"main:dyn":           r,
		"script:fromDefault": vm.InitialRealm(),
	} {
		if got[k] != want {
			t.Errorf("the realm of the request %s is not the expected one", k)
		}
	}
}

// TestImportMeta checks that import.meta has the properties that the host gives it.
func TestImportMeta(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"main": `globalThis.result = import.meta.url;`,
	})
	vm.SetImportMeta(func(_ context.Context, m *ekuma.Module) map[string]any {
		return map[string]any{
			"url": "memory:main",
		}
	})
	if got, want := l.run(t, "main").String(), "memory:main"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestImportMetaReentry(t *testing.T) {
	for _, panicOnce := range []bool{false, true} {
		t.Run(fmt.Sprintf("panic=%t", panicOnce), func(t *testing.T) {
			var vm ekuma.VM
			l := newMemoryModules(&vm, map[string]string{
				"main": `export function meta() { return import.meta; } globalThis.result = meta;`,
			})
			meta := l.run(t, "main")
			marker := new(int)
			var inner ekuma.Value
			var calls int
			vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
				calls++
				if calls == 1 {
					var err error
					inner, err = meta.Invoke(t.Context())
					if err != nil {
						t.Errorf("reentrant meta(): %v", err)
					}
					if panicOnce {
						panic(marker)
					}
				}
				return map[string]any{"self": inner}
			})
			if panicOnce {
				if got := recoverHostPanic(func() { _, _ = meta.Invoke(t.Context()) }); got != marker {
					t.Errorf("panic = %v, want original marker", got)
				}
				checkUnusable(t, func() { vm.Global() })
				return
			}
			if got := run(t, &vm, `const meta = result; meta() === meta().self`); got != "true" {
				t.Error("import.meta.self did not refer to the outer call's object")
			}
			if calls != 1 {
				t.Errorf("import.meta hook ran %d times, want 1", calls)
			}
		})
	}
}

func TestImportMetaReentrantMutation(t *testing.T) {
	t.Run("freeze", func(t *testing.T) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"main": `export function meta() { return import.meta; } globalThis.result = meta;`,
		})
		_ = l.run(t, "main")
		var calls int
		vm.SetImportMeta(func(ctx context.Context, _ *ekuma.Module) map[string]any {
			calls++
			if calls == 1 {
				if _, err := runScript(ctx, &vm, "freeze", `Object.freeze(result())`); err != nil {
					t.Errorf("reentrant freeze: %v", err)
				}
			}
			return map[string]any{"a": 1, "b": 2}
		})
		if got, want := run(t, &vm, `const m1 = result(); const m2 = result(); [m1 === m2, Object.isFrozen(m1), "a" in m1, "b" in m1].join()`), "true,true,false,false"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if calls != 1 {
			t.Errorf("import.meta hook ran %d times, want 1", calls)
		}
	})

	t.Run("non-configurable collision", func(t *testing.T) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"main": `export function meta() { return import.meta; } globalThis.result = meta;`,
		})
		_ = l.run(t, "main")
		var calls int
		vm.SetImportMeta(func(ctx context.Context, _ *ekuma.Module) map[string]any {
			calls++
			if calls == 1 {
				if _, err := runScript(ctx, &vm, "define", `Object.defineProperty(result(), "b", { value: "fixed", configurable: false })`); err != nil {
					t.Errorf("reentrant defineProperty: %v", err)
				}
			}
			return map[string]any{"a": 1, "b": 2, "c": 3}
		})
		if got, want := run(t, &vm, `const m1 = result(); const m2 = result(); [m1 === m2, m1.a, m1.b, m1.c].join()`), "true,1,fixed,3"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if calls != 1 {
			t.Errorf("import.meta hook ran %d times, want 1", calls)
		}
	})
}

// TestLongImportChain checks that loading, linking and evaluating a long chain of imports
// does not exhaust the Go stack.
func TestLongImportChain(t *testing.T) {
	const n = 20000
	var vm ekuma.VM
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		var i int
		if _, err := fmt.Sscanf(req.Specifier, "m%d", &i); err != nil {
			return nil, err
		}
		src := fmt.Sprintf(`export * from "m%d"; export const v%d = %d;`, i+1, i, i)
		if i == n {
			src = fmt.Sprintf(`export const v%d = %d;`, i, i)
		}
		return vm.ParseModule(t.Context(), req.Specifier, src)
	})
	m, err := vm.ParseModule(t.Context(), "main", fmt.Sprintf(`import { v%d } from "m0"; globalThis.result = v%d;`, n, n))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Evaluate(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := vm.Global().Get(t.Context(), "result")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int(); got != n {
		t.Errorf("got %d, want %d", got, n)
	}
}

func TestUnboundModule(t *testing.T) {
	const name = "main.js"
	u, err := ekuma.ParseUnboundModule(t.Context(), name, `
		import prefix from "./prefix.js";
		function next() {
			globalThis.count = (globalThis.count ?? 0) + 1;
			return prefix + globalThis.count;
		}
		export const message = next();
	`)
	if err != nil {
		t.Fatal(err)
	}

	for _, prefix := range []string{"A", "B"} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()
			var vm ekuma.VM
			r := vm.NewRealm()
			dep := r.NewDefaultExportSyntheticModule("prefix.js", r.ValueOf(prefix))
			var m *ekuma.Module
			vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				if req.Realm != r || req.Referrer != m || req.ReferrerName != name || req.Specifier != "./prefix.js" {
					t.Errorf("unexpected module request: %+v", req)
				}
				return dep, nil
			})
			for i := 1; i <= 2; i++ {
				m = r.BindModule(u)
				p, err := m.Evaluate(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if state, reason := p.PromiseState(); state != ekuma.PromiseFulfilled {
					t.Fatalf("module evaluation %v: %v", state, reason)
				}
				ns, err := m.Namespace(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				message, err := ns.Get(t.Context(), "message")
				if err != nil {
					t.Fatal(err)
				}
				if got, want := message.String(), prefix+strconv.Itoa(i); got != want {
					t.Errorf("binding %d: got %q, want %q", i, got, want)
				}
			}
		})
	}
}

func TestTest262ModuleJobs(t *testing.T) {
	synctest.Test(t, test262Runner.CheckModuleJobs)
}

func TestTest262ModuleRealms(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"marker_FIXTURE.js": "export const marker = globalThis.marker;",
		"marker.js": `/*---
flags: [module]
---*/
globalThis.marker = "outer";
assert.sameValue((await import("./marker_FIXTURE.js")).marker, "outer");
const shadow = new ShadowRealm();
shadow.evaluate('globalThis.marker = "inner"');
assert.sameValue(await shadow.importValue("./marker_FIXTURE.js", "marker"), "inner");
shadow.evaluate('globalThis.marker = "changed"');
assert.sameValue(await shadow.importValue("././marker_FIXTURE.js", "marker"), "inner");`,
		"data_FIXTURE.json": "[42]",
		"typed.js": `/*---
flags: [module]
---*/
const other = $262.createRealm();
const load = other.evalScript('(type => import("./data_FIXTURE.json", { with: { type } }))');
assert.sameValue(Object.getPrototypeOf((await load("json")).default), other.global.Array.prototype);
assert.sameValue(Object.getPrototypeOf((await load("bytes")).default), other.global.Uint8Array.prototype);
assert.sameValue((await load("text")).default, "[42]");`,
		"source.js": `/*---
flags: [module]
---*/
import source initial from "<module source>";
const other = $262.createRealm();
const src = await other.evalScript('import.source("<module source>")');
assert.sameValue(src === initial, false);
assert.sameValue(src instanceof other.global.$262.AbstractModuleSource, true);
assert.sameValue(await other.evalScript('import.source("<module source>")'), src);`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	test262Runner.RunScripts(t, dir)
}

// TestLargeModuleGraphs imports module graphs whose handling took time quadratic in their
// sizes, so that the import missed a deadline that the linear handling meets by far.
func TestLargeModuleGraphs(t *testing.T) {
	if raceEnabled {
		t.Skip("the graphs are too large for the race detector")
	}
	for _, tc := range []struct {
		name string
		n    int

		// src returns the source text of the module mi; m1 is the one imported. The modules
		// whose sources are empty are synthetic.
		src func(n, i int) string

		// want is what the root module computes from the namespace ns of m1.
		want string
		expr string
	}{
		{
			// The requests of m1 are told apart while it is parsed, and its dependencies
			// are listed while it is evaluated.
			name: "many requests",
			n:    240000,
			src: func(n, i int) string {
				if i != 1 {
					return ""
				}
				var b strings.Builder
				for j := 2; j < n; j++ {
					fmt.Fprintf(&b, "import 'm%d';\n", j)
				}
				b.WriteString("export const done = true;")
				return b.String()
			},
			expr: "ns.done",
			want: "true",
		},
		{
			name: "many indirect exports",
			n:    80000,
			src: func(n, i int) string {
				var b strings.Builder
				half := n / 2
				switch i {
				case 1:
					for j := range half {
						fmt.Fprintf(&b, "export {e%d as f%d} from 'm2';\n", j, j)
					}
					for j := half; j < n; j++ {
						fmt.Fprintf(&b, "export {e%d as f%d} from 'm3';\n", j, j)
					}
				case 2:
					for j := range half {
						fmt.Fprintf(&b, "export const e%d = %d;\n", j, j)
					}
				case 3:
					for j := half; j < n; j++ {
						fmt.Fprintf(&b, "export const e%d = %d;\n", j, j)
					}
				}
				return b.String()
			},
			expr: "Object.keys(ns).length + ':' + ns.f12345",
			want: "80000:12345",
		},
		{
			// Each name of the namespace of m1 is exported by a module further down a chain
			// of export * from.
			name: "long chain of export * from",
			n:    16000,
			src: func(n, i int) string {
				if i+1 < n {
					return fmt.Sprintf("export * from 'm%d'; export const v%d = %d;", i+1, i, i)
				}
				return "export const last = 1;"
			},
			expr: "Object.keys(ns).length + ':' + ns.v15000",
			want: "15999:15000",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			loaded := map[string]*ekuma.Module{}
			vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				if m, ok := loaded[req.Specifier]; ok {
					return m, nil
				}
				i, err := strconv.Atoi(strings.TrimPrefix(req.Specifier, "m"))
				if err != nil {
					return nil, err
				}
				src := tc.src(tc.n, i)
				if src == "" {
					m := vm.NewDefaultExportSyntheticModule(req.Specifier, ekuma.Undefined())
					loaded[req.Specifier] = m
					return m, nil
				}
				m, err := vm.ParseModule(t.Context(), req.Specifier, src)
				if err != nil {
					return nil, err
				}
				loaded[req.Specifier] = m
				return m, nil
			})
			// The dynamic import loads, links and evaluates m1 within the deadline.
			root, err := vm.ParseModule(t.Context(), "root", `const ns = await import("m1"); globalThis.result = String(`+tc.expr+`);`)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), linearTimeDeadline())
			defer cancel()
			p, err := root.Evaluate(ctx)
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			if state, reason := p.PromiseState(); state != ekuma.PromiseFulfilled {
				t.Fatalf("Evaluate: promise %v: %v", state, reason)
			}
			got, err := vm.Global().Get(t.Context(), "result")
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tc.want {
				t.Errorf("result = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestImportDeferEvaluatingAsyncSCC(t *testing.T) {
	var vm ekuma.VM
	sources := map[string]string{
		"b.js": `
			import "a.js";
			export const bVal = 1;
		`,
		"e.js": `
			import { bVal } from "b.js";
			export var eVal = 99 + bVal;
		`,
		"a.js": `
			import "b.js";
			import defer * as e from "e.js";
			import defer * as b from "b.js";
			let resolve;
			const p = new Promise(r => { resolve = r; });
			globalThis.log = [];
			Promise.resolve().then(() => {
				try { globalThis.log.push("e:" + e.eVal); }
				catch (err) { globalThis.log.push("e:" + err.name); }
				try { globalThis.log.push("b:" + b.bVal); }
				catch (err) { globalThis.log.push("b:" + err.name); }
				resolve();
			});
			await p;
			globalThis.after = () => e.eVal + ":" + b.bVal;
		`,
	}
	loaded := map[string]*ekuma.Module{}
	vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if m, ok := loaded[req.Specifier]; ok {
			return m, nil
		}
		m, err := vm.ParseModule(t.Context(), req.Specifier, sources[req.Specifier])
		if err != nil {
			return nil, err
		}
		loaded[req.Specifier] = m
		return m, nil
	})
	root, err := vm.ParseModule(t.Context(), "a.js", sources["a.js"])
	if err != nil {
		t.Fatal(err)
	}
	loaded["a.js"] = root
	p, err := root.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if state, reason := p.PromiseState(); state != ekuma.PromiseFulfilled {
		t.Fatalf("Evaluate: promise %v: %v", state, reason)
	}
	got := run(t, &vm, `globalThis.log.join(",") + "|" + globalThis.after()`)
	if want := "e:TypeError,b:TypeError|100:1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestImportDeferFailedAsyncDependency checks that a deferred import reports the error of an
// asynchronous dependency whose evaluation failed before the importer's.
func TestImportDeferFailedAsyncDependency(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"a": `await 0; throw new Error("a");`,
		"d": `import "a";`,
		"y": `import defer * as d from "d";`,
	})
	var reasons []ekuma.Value
	for _, name := range []string{"a", "y"} {
		m, err := l.load(t.Context(), ekuma.ModuleRequest{Specifier: name})
		if err != nil {
			t.Fatal(err)
		}
		p, err := m.Evaluate(t.Context())
		if err != nil {
			t.Fatalf("Evaluate %s: %v", name, err)
		}
		st, r := p.PromiseState()
		if st != ekuma.PromiseRejected {
			t.Fatalf("%s: got %v, want rejected", name, st)
		}
		reasons = append(reasons, r)
	}
	if !reasons[1].Equal(reasons[0]) {
		t.Errorf("y: got reason %v, want the error of a", reasons[1])
	}
}

func TestAsyncModuleSiblingFailure(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"root":   `import "first"; import "second";`,
		"first":  `import "root"; import "shared"; throw "first";`,
		"second": `import "root"; import "shared"; globalThis.ran = true; await 0; throw "second";`,
		"shared": `await 0;`,
		"later":  `import "second";`,
	})
	if state, reason := l.evaluate(t, "root").PromiseState(); state != ekuma.PromiseRejected || !reason.Equal(vm.ValueOf("first")) {
		t.Errorf("root = %v, %v, want rejection with first", state, reason)
	}
	ran, err := vm.Global().Get(t.Context(), "ran")
	if err != nil {
		t.Fatal(err)
	}
	if !ran.Equal(vm.ValueOf(true)) {
		t.Error("the second sibling did not run")
	}
	if state, reason := l.evaluate(t, "later").PromiseState(); state != ekuma.PromiseRejected || !reason.Equal(vm.ValueOf("second")) {
		t.Errorf("later = %v, %v, want rejection with second", state, reason)
	}
}

func TestImportDeferFailedAsyncDependencyGraphs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		root   string
		member string
	}{
		{
			name:   "failed synchronous importer",
			root:   `import "member";`,
			member: `import "bad";`,
		},
		{
			name:   "successful async cycle member",
			root:   `import "member"; await 0; throw "failed";`,
			member: `import "root"; await 0;`,
		},
		{
			name:   "synchronous cycle member",
			root:   `import "member"; await 0; throw "failed";`,
			member: `import "root";`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			l := newMemoryModules(&vm, map[string]string{
				"root":    tc.root,
				"member":  tc.member,
				"bad":     `await 0; throw "failed";`,
				"static":  `import defer * as ns from "member"; export {ns};`,
				"dynamic": `export const ns = await import.defer("member");`,
				"read":    `import {ns} from "static"; ns.x;`,
			})
			state, reason := l.evaluate(t, "root").PromiseState()
			if state != ekuma.PromiseRejected {
				t.Fatalf("root = %v, want rejected", state)
			}
			for _, name := range []string{"static", "dynamic"} {
				if state, v := l.evaluate(t, name).PromiseState(); state != ekuma.PromiseFulfilled {
					t.Errorf("%s = %v, %v, want fulfilled", name, state, v)
				}
			}
			if state, v := l.evaluate(t, "read").PromiseState(); state != ekuma.PromiseRejected || !v.Equal(reason) {
				t.Errorf("namespace access = %v, %v, want rejection with %v", state, v, reason)
			}
		})
	}
}

func TestImportDeferSyncReadiness(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"bad":     `throw "failed";`,
		"pending": `await new Promise(() => {});`,
		"failed":  `import "bad"; import "pending";`,
		"wrapper": `import defer * as ns from "failed"; import source src from "src"; export const x = 42;`,
		"main":    `import defer * as w from "wrapper"; globalThis.result = w.x;`,
	})
	l.modules["src"] = ekuma.NewSourceModule(vm.InitialRealm(), "src", "TestModuleSource")
	if state, _ := l.evaluate(t, "failed").PromiseState(); state != ekuma.PromiseRejected {
		t.Fatalf("failed = %v, want rejected", state)
	}
	if got := l.run(t, "main"); !got.Equal(vm.ValueOf(42)) {
		t.Errorf("wrapper.x = %v, want 42", got)
	}
}

func TestImportDeferReactionOrder(t *testing.T) {
	var vm ekuma.VM
	l := newMemoryModules(&vm, map[string]string{
		"main": `globalThis.result = "";
			try { await import.defer("wrapper"); } catch (e) { result += e; }`,
		"wrapper": `import "first"; import "second";`,
		"first":   `import "bad"; await 0;`,
		"bad":     `throw "error";`,
		"second": `Promise.resolve().then(() => {}).then(() => {}).then(() => { result += "job"; });
			await 0;`,
	})
	if got := l.run(t, "main").String(); got != "joberror" {
		t.Errorf("order = %q, want joberror", got)
	}
}

// TestModuleOperationCanceledBeforeStart checks that module operations return the cause of an
// already-done context without starting work and make the VM unusable.
func TestModuleOperationCanceledBeforeStart(t *testing.T) {
	cause := errors.New("already canceled")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)

	for _, tc := range []struct {
		name string
		call func(t *testing.T, ctx context.Context, vm *ekuma.VM, r *ekuma.Realm, m *ekuma.Module) error
	}{
		{
			name: "LoadRequestedModules",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				return m.LoadRequestedModules(ctx)
			},
		},
		{
			name: "Link",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				return m.Link(ctx)
			},
		},
		{
			name: "Namespace",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				_, err := m.Namespace(ctx)
				return err
			},
		},
		{
			name: "VM.ParseJSONModule",
			call: func(t *testing.T, ctx context.Context, vm *ekuma.VM, _ *ekuma.Realm, _ *ekuma.Module) error {
				_, err := vm.ParseJSONModule(ctx, "data.json", `{"a": 1}`)
				return err
			},
		},
		{
			name: "Realm.ParseJSONModule",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, r *ekuma.Realm, _ *ekuma.Module) error {
				_, err := r.ParseJSONModule(ctx, "data.json", `{"a": 1}`)
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			r := vm.NewRealm()
			loads := 0
			vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				loads++
				return vm.ParseModule(t.Context(), req.Specifier, `export const v = 1;`)
			})
			m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep"; export { v };`)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.call(t, ctx, &vm, r, m); !errors.Is(err, cause) {
				t.Fatalf("got %v, want %v", err, cause)
			}
			if loads != 0 {
				t.Errorf("module loader called %d times, want 0", loads)
			}
			checkUnusable(t, func() { tc.call(t, t.Context(), &vm, r, m) })
		})
	}
}

// TestModuleOperationCancelPendingJobs checks that a context stops queued jobs drained at the
// outermost boundary of LoadRequestedModules, Link, and Namespace.
func TestModuleOperationCancelPendingJobs(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(t *testing.T, ctx context.Context, vm *ekuma.VM, r *ekuma.Realm, m *ekuma.Module) error
	}{
		{
			name: "LoadRequestedModules",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				return m.LoadRequestedModules(ctx)
			},
		},
		{
			name: "Link",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				return m.Link(ctx)
			},
		},
		{
			name: "Namespace",
			call: func(t *testing.T, ctx context.Context, _ *ekuma.VM, _ *ekuma.Realm, m *ekuma.Module) error {
				_, err := m.Namespace(ctx)
				return err
			},
		},
	} {
		t.Run(tc.name+"/waitAsync", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				now := time.Unix(0, 0)
				vm.SetClock(func() time.Time { return now })
				r := vm.NewRealm()

				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				cause := errors.New("stop pending job")
				if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel(cause)
					synctest.Wait()
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(t.Context(), &vm, "setup", `
					const ia = new Int32Array(new SharedArrayBuffer(4));
					const p = Atomics.waitAsync(ia, 0, 0, 10).value;
					p.then(() => {
						stop();
						for (let i = 0; i < 2; i++) {}
						globalThis.afterLoop = true;
					});
					p.then(() => {
						globalThis.secondJob = true;
					});
				`); err != nil {
					t.Fatal(err)
				}
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					return vm.ParseModule(t.Context(), req.Specifier, `export const v = 1;`)
				})
				m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep"; export { v };`)
				if err != nil {
					t.Fatal(err)
				}

				now = now.Add(time.Second)
				if err := tc.call(t, ctx, &vm, r, m); !errors.Is(err, cause) {
					t.Fatalf("got %v, want %v", err, cause)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		})
	}

	for _, tc := range []struct {
		name string
		call func(ctx context.Context, m *ekuma.Module) error
	}{
		{
			name: "LoadRequestedModules",
			call: func(ctx context.Context, m *ekuma.Module) error { return m.LoadRequestedModules(ctx) },
		},
		{
			name: "Link",
			call: func(ctx context.Context, m *ekuma.Module) error { return m.Link(ctx) },
		},
		{
			name: "Namespace",
			call: func(ctx context.Context, m *ekuma.Module) error {
				_, err := m.Namespace(ctx)
				return err
			},
		},
	} {
		t.Run(tc.name+"/loaderJob", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				cause := errors.New("stop loader job")
				if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel(cause)
					synctest.Wait()
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					if _, err := runScript(t.Context(), &vm, "loader", `
						Promise.resolve().then(() => {
							stop();
							for (let i = 0; i < 2; i++) {}
							globalThis.afterLoop = true;
						});
					`); err != nil {
						return nil, err
					}
					return vm.ParseModule(t.Context(), req.Specifier, `export const v = 1;`)
				})
				m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep"; export { v };`)
				if err != nil {
					t.Fatal(err)
				}
				if err := tc.call(ctx, m); !errors.Is(err, cause) {
					t.Fatalf("got %v, want %v", err, cause)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		})
	}
}

// TestModuleOperationCancelInLoader checks that outer and inner contexts cancel reentrant VM calls
// made inside the module loader for LoadRequestedModules, Link, and Namespace.
func TestModuleOperationCancelInLoader(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(ctx context.Context, m *ekuma.Module) error
	}{
		{
			name: "LoadRequestedModules",
			call: func(ctx context.Context, m *ekuma.Module) error { return m.LoadRequestedModules(ctx) },
		},
		{
			name: "Link",
			call: func(ctx context.Context, m *ekuma.Module) error { return m.Link(ctx) },
		},
		{
			name: "Namespace",
			call: func(ctx context.Context, m *ekuma.Module) error {
				_, err := m.Namespace(ctx)
				return err
			},
		},
	} {
		t.Run(tc.name+"/outerContext", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				cause := errors.New("outer loader stop")
				if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel(cause)
					synctest.Wait()
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					if _, err := runScript(t.Context(), &vm, "loader", `stop(); for (let i = 0; i < 2; i++) {}`); err != nil {
						return nil, err
					}
					return vm.ParseModule(t.Context(), req.Specifier, `export const v = 1;`)
				})
				m, err := vm.ParseModule(t.Context(), "main", `import { v } from "dep"; export { v };`)
				if err != nil {
					t.Fatal(err)
				}
				if err := tc.call(ctx, m); !errors.Is(err, cause) {
					t.Fatalf("got %v, want %v", err, cause)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		})

		t.Run(tc.name+"/innerDoneContext", func(t *testing.T) {
			var vm ekuma.VM
			innerCause := errors.New("inner loader stop")
			innerCtx, innerCancel := context.WithCancelCause(t.Context())
			innerCancel(innerCause)
			vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				return vm.ParseJSONModule(innerCtx, req.Specifier, `{}`)
			})
			m, err := vm.ParseModule(t.Context(), "main", `import data from "dep" with { type: "json" }; export { data };`)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.call(t.Context(), m); !errors.Is(err, innerCause) {
				t.Fatalf("got %v, want %v", err, innerCause)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

func TestCancelParseJSONModule(t *testing.T) {
	text := "[" + strings.Repeat("[0],", 5000000) + "0]"
	for _, tc := range []struct {
		name  string
		parse func(ctx context.Context, vm *ekuma.VM, r *ekuma.Realm, name, src string) (*ekuma.Module, error)
	}{
		{
			name: "VM.ParseJSONModule",
			parse: func(ctx context.Context, vm *ekuma.VM, _ *ekuma.Realm, name, src string) (*ekuma.Module, error) {
				return vm.ParseJSONModule(ctx, name, src)
			},
		},
		{
			name: "Realm.ParseJSONModule",
			parse: func(ctx context.Context, _ *ekuma.VM, r *ekuma.Realm, name, src string) (*ekuma.Module, error) {
				return r.ParseJSONModule(ctx, name, src)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			r := vm.NewRealm()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			if _, err := tc.parse(ctx, &vm, r, "big.json", text); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("got %v, want context.DeadlineExceeded", err)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

func TestParseJSONModuleSemantics(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	// Invalid UTF-8 bytes are replaced with U+FFFD, matching StringFromGo / JSON.parse.
	m, err := vm.ParseJSONModule(ctx, "invalid-utf8.json", "{\"s\":\"a\xffb\"}")
	if err != nil {
		t.Fatalf("ParseJSONModule invalid UTF-8: %v", err)
	}
	ns, err := m.Namespace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	def, err := ns.Get(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	sVal, err := def.Get(ctx, "s")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sVal.String(), "a\uFFFDb"; got != want {
		t.Errorf("invalid UTF-8 string = %q, want %q", got, want)
	}

	// User overrides on Object.prototype and globalThis.JSON must not be triggered.
	if _, err := runScript(ctx, &vm, "tamper.js", `
		Object.defineProperty(Object.prototype, "a", {
			set() { throw new Error("setter called"); },
			configurable: true,
		});
		globalThis.JSON = { parse() { throw new Error("JSON.parse called"); } };
	`); err != nil {
		t.Fatal(err)
	}
	m2, err := vm.ParseJSONModule(ctx, "tampered.json", `{"a": 42, "__proto__": {"x": 1}}`)
	if err != nil {
		t.Fatalf("ParseJSONModule with tampered globals: %v", err)
	}
	ns2, err := m2.Namespace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	def2, err := ns2.Get(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	aVal, err := def2.Get(ctx, "a")
	if err != nil || !aVal.Equal(vm.ValueOf(42)) {
		t.Errorf("default.a = %v, %v, want 42, nil", aVal, err)
	}

	// SyntaxError belongs to the target realm and is wrapped as *ScriptError.
	other := vm.NewRealm()
	var ex *ekuma.ScriptError
	if _, err := other.ParseJSONModule(ctx, "bad.json", "{"); !errors.As(err, &ex) {
		t.Fatalf("got %v, want *ScriptError", err)
	}
	otherSyntaxError, err := other.Global().Get(ctx, "SyntaxError")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := ex.Value.InstanceOf(ctx, otherSyntaxError)
	if err != nil || !ok {
		t.Errorf("error instanceof other.SyntaxError = %v, %v, want true, nil", ok, err)
	}
}

func TestParseJSONModuleDoesNotDrainJobs(t *testing.T) {
	t.Run("top-level", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			useRealm   bool
			drainAwait bool
		}{
			{name: "VM/ScriptEvaluate", useRealm: false, drainAwait: false},
			{name: "Realm/AwaitJobs", useRealm: true, drainAwait: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := t.Context()
				var vm ekuma.VM
				now := time.Unix(0, 0)
				vm.SetClock(func() time.Time { return now })
				r := vm.NewRealm()

				var waitAsyncRan, promiseRan, cleanupRan bool
				var unhandledCount int
				vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
					unhandledCount++
				})
				for name, flag := range map[string]*bool{
					"onWaitAsync": &waitAsyncRan,
					"onPromise":   &promiseRan,
					"onCleanup":   &cleanupRan,
				} {
					b := flag
					if err := vm.Global().Set(ctx, name, vm.FuncOf(name, func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
						*b = true
						return nil, nil
					})); err != nil {
						t.Fatal(err)
					}
				}

				if _, err := runScript(ctx, &vm, "setup", `
					const ia = new Int32Array(new SharedArrayBuffer(4));
					Atomics.waitAsync(ia, 0, 0, 10).value.then(() => {
						onWaitAsync();
						Promise.resolve().then(() => onPromise());
						Promise.reject("unhandled");
					});
					globalThis.fr = new FinalizationRegistry(() => onCleanup());
					(() => {
						fr.register({}, "held");
					})();
				`); err != nil {
					t.Fatal(err)
				}

				// Advance the clock past the waitAsync deadline and trigger GC for FinalizationRegistry.
				now = now.Add(time.Second)
				runtime.GC()
				time.Sleep(10 * time.Millisecond)
				runtime.GC()

				parse := vm.ParseJSONModule
				if tc.useRealm {
					parse = r.ParseJSONModule
				}
				if _, err := parse(ctx, "ok.json", `{"a": 1}`); err != nil {
					t.Fatalf("ParseJSONModule(valid): %v", err)
				}
				var ex *ekuma.ScriptError
				if _, err := parse(ctx, "bad.json", `{`); !errors.As(err, &ex) {
					t.Fatalf("ParseJSONModule(invalid) = %v, want *ScriptError", err)
				}
				if waitAsyncRan || promiseRan || cleanupRan || unhandledCount != 0 {
					t.Fatalf("ParseJSONModule drained jobs: waitAsync=%t promise=%t cleanup=%t unhandled=%d",
						waitAsyncRan, promiseRan, cleanupRan, unhandledCount)
				}

				if tc.drainAwait {
					ran, err := vm.AwaitJobs(ctx)
					if err != nil {
						t.Fatalf("AwaitJobs: %v", err)
					}
					if !ran {
						t.Error("AwaitJobs reported no jobs ran")
					}
				} else {
					if _, err := runScript(ctx, &vm, "drain", `0`); err != nil {
						t.Fatalf("runScript(drain): %v", err)
					}
				}
				if !waitAsyncRan || !promiseRan || unhandledCount != 1 {
					t.Errorf("queued jobs after drain: waitAsync=%t promise=%t unhandled=%d, want true, true, 1",
						waitAsyncRan, promiseRan, unhandledCount)
				}

				// Ensure the FinalizationRegistry cleanup also runs once finalized and drained.
				deadline := time.Now().Add(5 * time.Second)
				for !cleanupRan {
					if time.Now().After(deadline) {
						t.Fatal("FinalizationRegistry cleanup never ran")
					}
					runtime.GC()
					if _, err := vm.AwaitJobs(ctx); err != nil {
						t.Fatalf("AwaitJobs(cleanup): %v", err)
					}
					time.Sleep(time.Millisecond)
				}
			})
		}
	})

	t.Run("reentrant inside Func", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		r := vm.NewRealm()
		var microtaskRan bool
		var unhandledCount int
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
			unhandledCount++
		})
		if err := vm.Global().Set(ctx, "onMicrotask", vm.FuncOf("onMicrotask", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			microtaskRan = true
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(ctx, "parseJSONInCallback", vm.FuncOf("parseJSONInCallback", func(cbCtx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			if _, err := vm.ParseJSONModule(cbCtx, "valid.json", `{"x": 1}`); err != nil {
				t.Errorf("VM.ParseJSONModule(valid): %v", err)
			}
			var ex *ekuma.ScriptError
			if _, err := vm.ParseJSONModule(cbCtx, "bad.json", `{`); !errors.As(err, &ex) {
				t.Errorf("VM.ParseJSONModule(invalid) = %v, want *ScriptError", err)
			}
			if _, err := r.ParseJSONModule(cbCtx, "rvalid.json", `{"y": 2}`); err != nil {
				t.Errorf("Realm.ParseJSONModule(valid): %v", err)
			}
			if _, err := r.ParseJSONModule(cbCtx, "rbad.json", `{`); !errors.As(err, &ex) {
				t.Errorf("Realm.ParseJSONModule(invalid) = %v, want *ScriptError", err)
			}
			if microtaskRan || unhandledCount != 0 {
				t.Errorf("ParseJSONModule inside Func drained jobs: microtask=%t unhandled=%d", microtaskRan, unhandledCount)
			}
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}

		res, err := runScript(ctx, &vm, "reentrant", `
			const log = [];
			Promise.resolve().then(() => { onMicrotask(); log.push("microtask"); });
			Promise.reject("unhandled-in-turn");
			parseJSONInCallback();
			log.push("after");
			log;
		`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := res.Call(ctx, "join", ",")
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "after,microtask" {
			t.Errorf("log = %q, want %q", got.String(), "after,microtask")
		}
		if !microtaskRan || unhandledCount != 1 {
			t.Errorf("after Evaluate: microtask=%t unhandled=%d, want true, 1", microtaskRan, unhandledCount)
		}
	})

	t.Run("reentrant inside SetModuleLoader", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		var microtaskRan bool
		var unhandledCount int
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
			unhandledCount++
		})
		if err := vm.Global().Set(ctx, "onMicrotask", vm.FuncOf("onMicrotask", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			microtaskRan = true
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}
		vm.SetModuleLoader(func(cbCtx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			var ex *ekuma.ScriptError
			if _, err := req.Realm.ParseJSONModule(cbCtx, "bad.json", `{`); !errors.As(err, &ex) {
				t.Errorf("ParseJSONModule(invalid) = %v, want *ScriptError", err)
			}
			m, err := vm.ParseJSONModule(cbCtx, req.Specifier, `{"ok": true}`)
			if err != nil {
				return nil, err
			}
			if microtaskRan || unhandledCount != 0 {
				t.Errorf("ParseJSONModule inside SetModuleLoader drained jobs: microtask=%t unhandled=%d", microtaskRan, unhandledCount)
			}
			return m, nil
		})
		m, err := vm.ParseModule(ctx, "main", `
			Promise.resolve().then(() => onMicrotask());
			Promise.reject("unhandled-in-module");
			const cfg = await import("cfg.json", { with: { type: "json" } });
			export const ok = cfg.default.ok;
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := m.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st, _ := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Errorf("Evaluate promise state = %v, want fulfilled", st)
		}
		if !microtaskRan || unhandledCount != 1 {
			t.Errorf("after Evaluate: microtask=%t unhandled=%d, want true, 1", microtaskRan, unhandledCount)
		}
	})

	t.Run("reentrant canceled ctx inside Func", func(t *testing.T) {
		for _, useRealm := range []bool{false, true} {
			name := "VM.ParseJSONModule"
			if useRealm {
				name = "Realm.ParseJSONModule"
			}
			t.Run(name, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				innerCause := errors.New("canceled in Func")
				innerCtx, innerCancel := context.WithCancelCause(t.Context())
				innerCancel(innerCause)

				fn := vm.FuncOf("fn", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					if useRealm {
						_, err := r.ParseJSONModule(innerCtx, "c.json", `{}`)
						return nil, err
					}
					_, err := vm.ParseJSONModule(innerCtx, "c.json", `{}`)
					return nil, err
				})
				if err := vm.Global().Set(t.Context(), "fn", fn); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(t.Context(), &vm, "call.js", `fn()`); !errors.Is(err, innerCause) {
					t.Errorf("Evaluate err = %v, want %v", err, innerCause)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		}
	})
}

func TestModuleEvaluatePanic(t *testing.T) {
	var vm ekuma.VM
	marker := errors.New("host panic")
	if err := vm.Global().Set(t.Context(), "boom", ekuma.Func(func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		panic(marker)
	})); err != nil {
		t.Fatal(err)
	}
	m, err := vm.ParseModule(t.Context(), "b", "await 1; boom()")
	if err != nil {
		t.Fatal(err)
	}
	if got := recoverHostPanic(func() { m.Evaluate(t.Context()) }); got != marker {
		t.Errorf("panic = %v, want original marker", got)
	}
	checkUnusable(t, func() { m.Evaluate(t.Context()) })
}

func TestImportSourceLoadAndLink(t *testing.T) {
	ctx := t.Context()

	t.Run("NoRecursiveLoadOrLink", func(t *testing.T) {
		var vm ekuma.VM
		var requested []string
		target, err := vm.ParseModule(ctx, "target", `import { missing } from "dep"; export const x = missing;`)
		if err != nil {
			t.Fatal(err)
		}
		dep, err := vm.ParseModule(ctx, "dep", `export const other = 1;`)
		if err != nil {
			t.Fatal(err)
		}
		vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			requested = append(requested, req.Specifier)
			switch req.Specifier {
			case "target":
				return target, nil
			case "dep":
				return dep, nil
			default:
				return nil, errors.New("unexpected specifier: " + req.Specifier)
			}
		})

		main, err := vm.ParseModule(ctx, "main", `import source s from "target";`)
		if err != nil {
			t.Fatal(err)
		}
		if err := main.LoadRequestedModules(ctx); err != nil {
			t.Fatalf("LoadRequestedModules: %v", err)
		}
		if !slices.Equal(requested, []string{"target"}) {
			t.Errorf("requested during LoadRequestedModules = %v, want [target]", requested)
		}

		// Link must fail with SyntaxError from GetModuleSource without linking target
		// (which would otherwise surface a missing-export SyntaxError on dep or crash on
		// unloaded dep).
		err = main.Link(ctx)
		var se *ekuma.ScriptError
		if !errors.As(err, &se) {
			t.Fatalf("Link error = %v, want *ScriptError", err)
		}
		syntaxErrorCtor, err := vm.Global().Get(ctx, "SyntaxError")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := se.Value.InstanceOf(ctx, syntaxErrorCtor); err != nil || !ok {
			t.Errorf("Link error instanceof SyntaxError = %v, %v, want true, nil", ok, err)
		}
		if !slices.Equal(requested, []string{"target"}) {
			t.Errorf("requested after Link = %v, want [target]", requested)
		}

		// target itself was not prematurely moved past moduleNew, so loading it directly
		// still requests dep.
		if err := target.LoadRequestedModules(ctx); err != nil {
			t.Fatalf("target.LoadRequestedModules: %v", err)
		}
		if !slices.Equal(requested, []string{"target", "dep"}) {
			t.Errorf("requested after target.LoadRequestedModules = %v, want [target dep]", requested)
		}
	})

	t.Run("MixedSourceAndEvaluationEdge", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			src  string
		}{
			{
				name: "Evaluation",
				src:  `import source s from "target"; import { x } from "target";`,
			},
			{
				name: "Defer",
				src:  `import source s from "target"; import defer * as ns from "target";`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var vm ekuma.VM
				var requested []string
				target, err := vm.ParseModule(ctx, "target", `import { y } from "dep"; export const x = y;`)
				if err != nil {
					t.Fatal(err)
				}
				dep, err := vm.ParseModule(ctx, "dep", `export const y = 42;`)
				if err != nil {
					t.Fatal(err)
				}
				vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					requested = append(requested, req.Specifier)
					switch req.Specifier {
					case "target":
						return target, nil
					case "dep":
						return dep, nil
					default:
						return nil, errors.New("unexpected specifier: " + req.Specifier)
					}
				})

				main, err := vm.ParseModule(ctx, "main", tc.src)
				if err != nil {
					t.Fatal(err)
				}
				if err := main.LoadRequestedModules(ctx); err != nil {
					t.Fatalf("LoadRequestedModules: %v", err)
				}
				if !slices.Contains(requested, "dep") {
					t.Errorf("requested = %v, want dep to be loaded via non-source edge", requested)
				}
				// target and dep are both loaded and can be linked and evaluated.
				if err := target.Link(ctx); err != nil {
					t.Fatalf("target.Link: %v", err)
				}
				if _, err := target.Evaluate(ctx); err != nil {
					t.Fatalf("target.Evaluate: %v", err)
				}
				ns, err := target.Namespace(ctx)
				if err != nil {
					t.Fatal(err)
				}
				x, err := ns.Get(ctx, "x")
				if err != nil || !x.Equal(vm.ValueOf(42)) {
					t.Errorf("target.x = %v, %v, want 42, nil", x, err)
				}
			})
		}
	})
}

func TestImportDeferMicrotaskOrder(t *testing.T) {
	ctx := t.Context()

	t.Run("SyncModules", func(t *testing.T) {
		var vm ekuma.VM
		newMemoryModules(&vm, map[string]string{
			"sync1": `globalThis.sync1Evaluated = true; export const a = 1;`,
			"sync2": `globalThis.sync2Evaluated = true; export const b = 2;`,
		})

		if _, err := runScript(ctx, &vm, "main.js", `
			globalThis.log = [];
			import("sync2").then(() => log.push("import"));
			import.defer("sync1").then(() => log.push("defer"));
			Promise.resolve()
				.then(() => log.push("t1"))
				.then(() => log.push("t2"))
				.then(() => log.push("t3"));
		`); err != nil {
			t.Fatal(err)
		}

		got := run(t, &vm, `log.join(",")`)
		want := "t1,defer,t2,import,t3"
		if got != want {
			t.Errorf("microtask order = %q, want %q", got, want)
		}
		if got := run(t, &vm, `Boolean(globalThis.sync1Evaluated) + "," + Boolean(globalThis.sync2Evaluated)`); got != "false,true" {
			t.Errorf("evaluated flags = %q, want %q", got, "false,true")
		}
	})

	t.Run("TLADependentModule", func(t *testing.T) {
		var vm ekuma.VM
		newMemoryModules(&vm, map[string]string{
			"tla":      `await Promise.resolve(); log.push("tla-body"); export const x = 7;`,
			"with_tla": `import { x } from "tla"; log.push("with_tla-body"); export const v = x + 1;`,
			"sync":     `export const s = 1;`,
		})

		if _, err := runScript(ctx, &vm, "main.js", `
			globalThis.log = [];
			import.defer("with_tla").then(ns => {
				log.push("defer-settled");
				log.push("v=" + ns.v);
			});
			import("sync").then(() => log.push("import-sync"));
			Promise.resolve()
				.then(() => log.push("t1"))
				.then(() => log.push("t2"));
		`); err != nil {
			t.Fatal(err)
		}

		got := run(t, &vm, `log.join(",")`)
		// t1 runs at tick 1; tla resumes at tick 2 before t2; import-sync settles at tick 3
		// before defer-settled, and with_tla-body runs only when ns.v is read.
		want := "t1,tla-body,t2,import-sync,defer-settled,with_tla-body,v=8"
		if got != want {
			t.Errorf("microtask order = %q, want %q", got, want)
		}
	})
}

func TestModuleLoaderScriptErrorWrappingSyntaxError(t *testing.T) {
	ctx := t.Context()

	makeScriptSyntaxErr := func(t *testing.T, vm *ekuma.VM) (*ekuma.ScriptError, ekuma.Value) {
		t.Helper()
		fail := vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return nil, &ekuma.SyntaxError{
				File:    "bad.js",
				Line:    1,
				Column:  1,
				Message: "unexpected token",
			}
		})
		if err := vm.Global().Set(ctx, "fail", fail); err != nil {
			t.Fatal(err)
		}
		_, err := runScript(ctx, vm, "make.js", `
			try {
				fail();
			} catch (e) {
				e.tag = "preserved";
				globalThis.origErr = e;
				throw e;
			}
		`)
		se, ok := errors.AsType[*ekuma.ScriptError](err)
		if !ok || se == nil {
			t.Fatalf("got err %T (%v), want *ScriptError", err, err)
		}
		orig, err := vm.Global().Get(ctx, "origErr")
		if err != nil {
			t.Fatal(err)
		}
		return se, orig
	}

	t.Run("SameVMPreservesIdentity", func(t *testing.T) {
		var vm ekuma.VM
		se, _ := makeScriptSyntaxErr(t, &vm)
		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			return nil, se
		})
		got := run(t, &vm, `
			let matched = false;
			import("dep").catch(e => {
				matched = (e === globalThis.origErr && e.tag === "preserved");
			});
			matched;
		`)
		// Wait for promise reaction already drained by runScript; check matched.
		got = run(t, &vm, `matched`)
		if got != "true" {
			t.Errorf("matched = %q, want %q", got, "true")
		}
	})

	t.Run("CrossVMPanics", func(t *testing.T) {
		var vm1, vm2 ekuma.VM
		se, _ := makeScriptSyntaxErr(t, &vm1)
		vm2.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			return nil, se
		})
		var panicked bool
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
				}
			}()
			_, _ = runScript(ctx, &vm2, "main.js", `import("dep")`)
		}()
		if !panicked {
			t.Error("expected panic when module loader returns *ScriptError from another VM")
		}
	})
}

func TestDeferredNamespaceReExport(t *testing.T) {
	t.Run("DiamondStarExport", func(t *testing.T) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"leaf": `
				globalThis.log.push("leaf");
				export const value = 42;
			`,
			"a": `
				import defer * as ns from "leaf";
				export { ns };
			`,
			"b": `
				import defer * as ns from "leaf";
				export { ns };
			`,
			"mid": `
				export * from "a";
				export * from "b";
			`,
			"main": `
				import { ns } from "mid";
				import * as midNs from "mid";
				const before = globalThis.log.length;
				const same = midNs.ns === ns;
				const stillBefore = globalThis.log.length;
				const val = ns.value;
				const after = globalThis.log.length;
				globalThis.result = [before, same, stillBefore, val, after].join(",");
			`,
		})
		if _, err := runScript(t.Context(), &vm, "init.js", `globalThis.log = [];`); err != nil {
			t.Fatal(err)
		}
		v := l.run(t, "main")
		if got, want := v.String(), "0,true,0,42,1"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("ConflictWithEagerNamespace", func(t *testing.T) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"leaf": `export const value = 1;`,
			"a": `
				import defer * as ns from "leaf";
				export { ns };
			`,
			"b": `
				import * as ns from "leaf";
				export { ns };
			`,
			"mid": `
				export * from "a";
				export * from "b";
			`,
			"main": `import { ns } from "mid"; void ns;`,
		})
		m, err := l.load(t.Context(), ekuma.ModuleRequest{Specifier: "main"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(t.Context()); err == nil {
			t.Errorf("Evaluate succeeded for conflicting eager/deferred namespace star exports, want SyntaxError")
		}
	})
}

// TestBindModuleInCanceledCallback checks that BindModule completes without panicking when
// called inside a host callback after the active context has been canceled, and that the
// enclosing evaluation still unwinds with the cancellation cause once the callback returns.
func TestBindModuleInCanceledCallback(t *testing.T) {
	u, err := ekuma.ParseUnboundModule(t.Context(), "bound.mjs", `export const value = globalThis.tag;`)
	if err != nil {
		t.Fatal(err)
	}
	binders := []struct {
		name  string
		bind  func(vm *ekuma.VM, r *ekuma.Realm) *ekuma.Module
		parse func(ctx context.Context, vm *ekuma.VM, r *ekuma.Realm, name, src string) (*ekuma.Module, error)
	}{
		{
			name: "VM",
			bind: func(vm *ekuma.VM, _ *ekuma.Realm) *ekuma.Module {
				return vm.BindModule(u)
			},
			parse: func(ctx context.Context, vm *ekuma.VM, _ *ekuma.Realm, name, src string) (*ekuma.Module, error) {
				return vm.ParseModule(ctx, name, src)
			},
		},
		{
			name: "Realm",
			bind: func(_ *ekuma.VM, r *ekuma.Realm) *ekuma.Module {
				return r.BindModule(u)
			},
			parse: func(ctx context.Context, _ *ekuma.VM, r *ekuma.Realm, name, src string) (*ekuma.Module, error) {
				return r.ParseModule(ctx, name, src)
			},
		},
	}
	for _, b := range binders {
		t.Run("SetModuleLoader/"+b.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				cause := errors.New("canceled in SetModuleLoader")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var bound *ekuma.Module
				var afterBind bool
				var panicked any
				vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
					defer func() {
						panicked = recover()
					}()
					cancel(cause)
					synctest.Wait()
					bound = b.bind(&vm, r)
					afterBind = true
					return bound, nil
				})
				m, err := b.parse(t.Context(), &vm, r, "main.mjs", `import { value } from "dep"; globalThis.after = value;`)
				if err != nil {
					t.Fatal(err)
				}

				_, err = m.Evaluate(ctx)
				if !errors.Is(err, cause) {
					t.Errorf("Evaluate error = %v, want %v", err, cause)
				}
				if panicked != nil {
					t.Errorf("BindModule panicked with %T (%v)", panicked, panicked)
				}
				if !afterBind {
					t.Errorf("module loader did not reach statement after BindModule")
				}
				if bound == nil {
					t.Fatal("BindModule returned nil")
				}
				checkUnusable(t, func() { bound.Evaluate(t.Context()) })
			})
		})

		t.Run("Func/"+b.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				cause := errors.New("canceled in Func")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var bound *ekuma.Module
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
					t.Errorf("BindModule panicked with %T (%v)", panicked, panicked)
				}
				if !afterBind {
					t.Errorf("host callback did not reach statement after BindModule")
				}
				if bound == nil {
					t.Fatal("BindModule returned nil")
				}
				checkUnusable(t, func() { bound.Evaluate(t.Context()) })
			})
		})
	}
}

func TestCrossRealmAsyncModuleDetachedDepRealm(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	rDep := vm.NewRealm()
	ekuma.InstallGlobalProxy(rDep, ekuma.Undefined(), nil, false)
	rImp := vm.NewRealm()
	ekuma.InstallGlobalProxy(rImp, ekuma.Undefined(), nil, false)

	depP, depRes := rDep.NewPromise()
	if err := rDep.Global().Set(ctx, "depPromise", depP); err != nil {
		t.Fatal(err)
	}
	impP, impRes := rImp.NewPromise()
	if err := rImp.Global().Set(ctx, "impPromise", impP); err != nil {
		t.Fatal(err)
	}

	enteredByStage := map[string]bool{}
	if err := rImp.Global().Set(ctx, "detachDep", rImp.FuncOf("detachDep", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		ekuma.DetachGlobalProxy(rDep)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := rImp.Global().Set(ctx, "checkRealm", rImp.FuncOf("checkRealm", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		enteredByStage[args[0].String()] = ekuma.IsEnteredRealm(rImp)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}

	depMod, err := rDep.ParseModule(ctx, "dep.mjs", `await depPromise; export const x = 42;`)
	if err != nil {
		t.Fatal(err)
	}
	syncImpMod, err := rImp.ParseModule(ctx, "syncImp.mjs", `
		import { x } from "dep.mjs";
		checkRealm("sync-imp");
		detachDep();
		globalThis.syncResult = x;
	`)
	if err != nil {
		t.Fatal(err)
	}
	impMod, err := rImp.ParseModule(ctx, "imp.mjs", `
		import { x } from "dep.mjs";
		checkRealm("async-before-await");
		await impPromise;
		checkRealm("async-after-await");
		globalThis.result = x;
	`)
	if err != nil {
		t.Fatal(err)
	}

	vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Specifier == "dep.mjs" {
			return depMod, nil
		}
		return nil, nil
	})

	syncEvalP, err := syncImpMod.Evaluate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := syncEvalP.PromiseState(); state != ekuma.PromisePending {
		t.Fatalf("initial syncEvalP state = %v, want PromisePending", state)
	}
	evalP, err := impMod.Evaluate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := evalP.PromiseState(); state != ekuma.PromisePending {
		t.Fatalf("initial evalP state = %v, want PromisePending", state)
	}

	if err := depRes.Resolve(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := impRes.Resolve(ctx, nil); err != nil {
		t.Fatal(err)
	}

	if state, _ := syncEvalP.PromiseState(); state != ekuma.PromiseFulfilled {
		t.Errorf("syncEvalP state after detaching dep realm = %v, want PromiseFulfilled", state)
	}
	if state, _ := evalP.PromiseState(); state != ekuma.PromiseFulfilled {
		t.Errorf("evalP state after detaching dep realm = %v, want PromiseFulfilled", state)
	}
	for _, stage := range []string{"sync-imp", "async-before-await", "async-after-await"} {
		if !enteredByStage[stage] {
			t.Errorf("%s did not run with rImp as entered realm", stage)
		}
	}
	if ekuma.IsEnteredRealm(rImp) || ekuma.IsEnteredRealm(rDep) {
		t.Error("entered realm was not restored after evaluation")
	}
	if res, err := rImp.Global().Get(ctx, "syncResult"); err != nil {
		t.Fatal(err)
	} else if res.Int() != 42 {
		t.Errorf("rImp.globalThis.syncResult = %v, want 42", res)
	}
	if res, err := rImp.Global().Get(ctx, "result"); err != nil {
		t.Fatal(err)
	} else if res.Int() != 42 {
		t.Errorf("rImp.globalThis.result = %v, want 42", res)
	}
}

func TestDynamicImportDeferTLAAndNamespaceLimit(t *testing.T) {
	ctx := t.Context()

	t.Run("PhaseDeferDoesNotCreateNonDeferredNamespace", func(t *testing.T) {
		var vm ekuma.VM
		newMemoryModules(&vm, map[string]string{
			"tla": `await Promise.resolve();`,
			"dep": `import "tla"; export const a = 1; export const then = 2;`,
		})
		// Non-deferred namespace has 2 exports + @@toStringTag = 3 > 2,
		// whereas deferred namespace excludes "then" so it has 1 export + @@toStringTag = 2 <= 2.
		prev := ekuma.SetMaxValueSliceLenForTest(2)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		p, err := runScript(ctx, &vm, "import.js", `import.defer("dep")`)
		if err != nil {
			t.Fatal(err)
		}
		state, ns := p.PromiseState()
		if state != ekuma.PromiseFulfilled {
			t.Fatalf("import.defer('dep') = %v, %v, want fulfilled", state, ns)
		}
		if err := vm.Global().Set(ctx, "ns", ns); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `ns[Symbol.toStringTag] + ":" + ns.a`); got != "Deferred Module:1" {
			t.Errorf("deferred namespace = %q, want %q", got, "Deferred Module:1")
		}
	})

	t.Run("NamespaceLimitRejectsDynamicImportPromise", func(t *testing.T) {
		for _, expr := range []string{`import("dep")`, `import.defer("dep")`} {
			t.Run(expr, func(t *testing.T) {
				var vm ekuma.VM
				newMemoryModules(&vm, map[string]string{
					"tla": `await Promise.resolve();`,
					"dep": `import "tla"; export const a = 1;`,
				})
				// 1 export + @@toStringTag = 2 > 1 -> newNamespace throws RangeError.
				prev := ekuma.SetMaxValueSliceLenForTest(1)
				defer ekuma.SetMaxValueSliceLenForTest(prev)

				p, err := runScript(ctx, &vm, "import.js", expr)
				if err != nil {
					t.Fatal(err)
				}
				state, reason := p.PromiseState()
				if state != ekuma.PromiseRejected {
					t.Fatalf("%s = %v, %v, want rejected", expr, state, reason)
				}
				rangeErrorCtor, err := vm.Global().Get(ctx, "RangeError")
				if err != nil {
					t.Fatal(err)
				}
				if ok, err := reason.InstanceOf(ctx, rangeErrorCtor); err != nil || !ok {
					t.Errorf("%s rejection instanceof RangeError = %v, %v, want true, nil", expr, ok, err)
				}
			})
		}
	})
}

func TestModuleExportStarCancellation(t *testing.T) {
	ctx := t.Context()

	buildChain := func(t *testing.T, vm *ekuma.VM, depth int, cyclic bool, importNamed bool) *ekuma.Module {
		t.Helper()
		sources := make(map[string]string, depth+1)
		var leaf strings.Builder
		for i := range 40 {
			fmt.Fprintf(&leaf, "export const e%d = %d;\n", i, i)
		}
		if cyclic {
			leaf.WriteString(`export * from "m0";` + "\n")
		}
		sources[fmt.Sprintf("m%d", depth)] = leaf.String()
		for i := range depth {
			var b strings.Builder
			fmt.Fprintf(&b, "export * from \"m%d\";\n", i+1)
			if i == 0 && importNamed {
				b.WriteString("import { e0 } from \"m1\";\nexport const top = e0;\n")
			}
			sources[fmt.Sprintf("m%d", i)] = b.String()
		}
		l := newMemoryModules(vm, sources)
		root, err := l.load(ctx, ekuma.ModuleRequest{
			Specifier: "m0",
		})
		if err != nil {
			t.Fatal(err)
		}
		return root
	}

	t.Run("NamespaceCyclicAndAcyclic", func(t *testing.T) {
		for _, cyclic := range []bool{false, true} {
			t.Run(fmt.Sprintf("cyclic=%t", cyclic), func(t *testing.T) {
				var vm ekuma.VM
				root := buildChain(t, &vm, 1200, cyclic, false)
				if err := root.Link(ctx); err != nil {
					t.Fatalf("Link: %v", err)
				}
				var err error
				ekuma.MeasureVMPoll(&vm, 1, func() {
					_, err = root.Namespace(ctx)
				})
				if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
					t.Errorf("Namespace error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
				}
				checkUnusable(t, func() {
					_, _ = runScript(ctx, &vm, "after.js", "1")
				})
			})
		}
	})

	t.Run("LinkDeepExportStar", func(t *testing.T) {
		var vm ekuma.VM
		root := buildChain(t, &vm, 1200, false, true)
		if err := root.LoadRequestedModules(ctx); err != nil {
			t.Fatalf("LoadRequestedModules: %v", err)
		}
		var err error
		ekuma.MeasureVMPoll(&vm, 1, func() {
			err = root.Link(ctx)
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("Link error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})

	t.Run("LoadRequestedModulesMidGraphCancel", func(t *testing.T) {
		var vm ekuma.VM
		const depth = 200
		sources := make(map[string]string, depth+1)
		for i := range depth {
			sources[fmt.Sprintf("m%d", i)] = fmt.Sprintf("import \"m%d\";", i+1)
		}
		sources[fmt.Sprintf("m%d", depth)] = "export const x = 1;"
		modules := make(map[string]*ekuma.Module, depth+1)
		for name, src := range sources {
			m, err := vm.ParseModule(ctx, name, src)
			if err != nil {
				t.Fatal(err)
			}
			modules[name] = m
		}
		loadCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		calls := 0
		vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			calls++
			if calls == 50 {
				cancel()
			}
			return modules[req.Specifier], nil
		})
		err := modules["m0"].LoadRequestedModules(loadCtx)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("LoadRequestedModules error = %v, want %v", err, context.Canceled)
		}
		if calls >= depth {
			t.Errorf("loader called %d times, want early stop before %d", calls, depth)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})
}

func TestImportDeferLinearScalingAndCancellation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	chainLen := 2500
	if testing.Short() {
		chainLen = 600
	}

	buildDeferChain := func(t *testing.T, vm *ekuma.VM, n int, tailTLA bool) *ekuma.Module {
		t.Helper()
		sources := make(map[string]string, n)
		for i := range n - 1 {
			sources[fmt.Sprintf("m%d", i)] = fmt.Sprintf(
				"import defer * as d from \"m%d\";\nimport \"m%d\";\nexport const v = %d;\n",
				i+1, i+1, i,
			)
		}
		if tailTLA {
			sources[fmt.Sprintf("m%d", n-1)] = "await Promise.resolve();\nexport const v = 999;\n"
		} else {
			sources[fmt.Sprintf("m%d", n-1)] = "export const v = 999;\n"
		}
		l := newMemoryModules(vm, sources)
		root, err := l.load(ctx, ekuma.ModuleRequest{
			Specifier: "m0",
		})
		if err != nil {
			t.Fatal(err)
		}
		return root
	}

	t.Run("LinearChainEvaluation", func(t *testing.T) {
		for _, tailTLA := range []bool{false, true} {
			t.Run(fmt.Sprintf("tailTLA=%t", tailTLA), func(t *testing.T) {
				var vm ekuma.VM
				root := buildDeferChain(t, &vm, chainLen, tailTLA)
				p, err := root.Evaluate(ctx)
				if err != nil {
					t.Fatalf("Evaluate: %v", err)
				}
				if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
					t.Fatalf("Evaluate promise = %v, %v, want fulfilled", st, r)
				}
			})
		}
	})

	t.Run("CycleBelowDeferPreservesActiveCycleOrder", func(t *testing.T) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"main": `
				import defer * as d1 from "m1";
				import "m1";
				globalThis.result = globalThis.order.join(",");
			`,
			"m1": `
				import defer * as d2 from "m2";
				import "m2";
				globalThis.order.push("m1");
			`,
			"m2": `
				import "m1";
				import "tla";
				globalThis.order.push("m2");
			`,
			"tla": `
				globalThis.order = ["tla-start"];
				await Promise.resolve();
				globalThis.order.push("tla-end");
			`,
		})
		if got := l.run(t, "main").String(); got != "tla-start,tla-end,m2,m1" {
			t.Errorf("order = %q, want %q", got, "tla-start,tla-end,m2,m1")
		}
	})

	t.Run("EvaluateCancellation", func(t *testing.T) {
		var vm ekuma.VM
		root := buildDeferChain(t, &vm, chainLen, false)
		if err := root.Link(ctx); err != nil {
			t.Fatalf("Link: %v", err)
		}
		var err error
		ekuma.MeasureVMPoll(&vm, 1, func() {
			_, err = root.Evaluate(ctx)
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("Evaluate error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})

	t.Run("ReadyForSyncExecutionCancellation", func(t *testing.T) {
		var vm ekuma.VM
		n := chainLen
		sources := make(map[string]string, n+1)
		sources["entry"] = "import defer * as ns from \"m0\";\nglobalThis.ns = ns;\n"
		for i := range n - 1 {
			sources[fmt.Sprintf("m%d", i)] = fmt.Sprintf("import \"m%d\";\nexport const v = %d;\n", i+1, i)
		}
		sources[fmt.Sprintf("m%d", n-1)] = "export const v = 1;\n"
		l := newMemoryModules(&vm, sources)
		entry, err := l.load(ctx, ekuma.ModuleRequest{
			Specifier: "entry",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Evaluate(ctx); err != nil {
			t.Fatalf("entry Evaluate: %v", err)
		}
		trigger, err := vm.ParseScript(ctx, "trigger.js", "globalThis.ns.v;")
		if err != nil {
			t.Fatal(err)
		}
		// Trigger cancellation mid-traversal inside readyForSyncExecution / evaluateModuleSync.
		ekuma.MeasureVMPoll(&vm, 1, func() {
			_, err = trigger.Evaluate(ctx)
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("deferred namespace access error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})
}

func TestGetActiveScriptOrModule(t *testing.T) {
	ctx := t.Context()

	t.Run("DynamicFunctionAndIndirectEvalFromModule", func(t *testing.T) {
		var vm ekuma.VM
		var mainMod *ekuma.Module
		type loadRecord struct {
			referrer     *ekuma.Module
			referrerName string
			realm        *ekuma.Realm
			specifier    string
		}
		var loads []loadRecord
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loads = append(loads, loadRecord{
				referrer:     req.Referrer,
				referrerName: req.ReferrerName,
				realm:        req.Realm,
				specifier:    req.Specifier,
			})
			switch req.Specifier {
			case "./dep.mjs":
				return req.Realm.ParseModule(ctx, "./dep.mjs", `export const val = 42;`)
			case "./eval-dep.mjs":
				return req.Realm.ParseModule(ctx, "./eval-dep.mjs", `export const val = 99;`)
			default:
				return nil, fmt.Errorf("unexpected specifier %q", req.Specifier)
			}
		})

		var err error
		mainMod, err = vm.ParseModule(ctx, "main.mjs", `
			// Created in a Promise reaction job when the call stack is empty, so [[ScriptOrModule]] is null.
			const dynImport = await Promise.resolve('return import("./dep.mjs")').then(Function);
			const indirectEval = await Promise.resolve('return (0, eval)(\'import("./eval-dep.mjs")\')').then(Function);

			const ns1 = await dynImport();
			const ns2 = await dynImport();
			const ns3 = await indirectEval();
			globalThis.result = ns1.val + ":" + (ns1 === ns2) + ":" + ns3.val;
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := mainMod.Evaluate(ctx)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("Evaluate promise = %v, %v", st, r)
		}
		got, err := vm.Global().Get(ctx, "result")
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "42:true:99" {
			t.Errorf("result = %q, want %q", got.String(), "42:true:99")
		}
		// ./dep.mjs must be loaded only once (hitting main.mjs's [[LoadedModules]] cache).
		if len(loads) != 2 {
			t.Fatalf("loads = %d, want 2 (%+v)", len(loads), loads)
		}
		for i, rec := range loads {
			if rec.referrer != mainMod || rec.referrerName != "main.mjs" || rec.realm != vm.InitialRealm() {
				t.Errorf("load[%d] = %+v, want referrer=main.mjs in initial realm", i, rec)
			}
		}
	})

	t.Run("UnnamedScript", func(t *testing.T) {
		var vm ekuma.VM
		loadCount := 0
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loadCount++
			if req.Referrer != nil || req.ReferrerName != "" {
				t.Errorf("unexpected referrer: %v %q", req.Referrer, req.ReferrerName)
			}
			return req.Realm.ParseModule(ctx, "./dep.mjs", fmt.Sprintf(`export const n = %d;`, loadCount))
		})

		// First unnamed script: null-ScriptOrModule dynamic Function must resolve against
		// this script's distinct Script Record (not the realm referrer), sharing its [[LoadedModules]].
		s1, err := vm.ParseScript(ctx, "", `
			(async () => {
				const dyn = await Promise.resolve('return import("./dep.mjs")').then(Function);
				const a = await import("./dep.mjs");
				const b = await dyn();
				globalThis.r1 = a.n + ":" + (a === b);
			})();
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s1.Evaluate(ctx); err != nil {
			t.Fatal(err)
		}
		r1, err := vm.Global().Get(ctx, "r1")
		if err != nil {
			t.Fatal(err)
		}
		if r1.String() != "1:true" {
			t.Errorf("r1 = %q, want %q", r1.String(), "1:true")
		}
		if loadCount != 1 {
			t.Errorf("loadCount after first unnamed script = %d, want 1", loadCount)
		}

		// A second unnamed script has its own distinct Script Record and [[LoadedModules]].
		s2, err := vm.ParseScript(ctx, "", `
			(async () => {
				const c = await import("./dep.mjs");
				globalThis.r2 = String(c.n);
			})();
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s2.Evaluate(ctx); err != nil {
			t.Fatal(err)
		}
		r2, err := vm.Global().Get(ctx, "r2")
		if err != nil {
			t.Fatal(err)
		}
		if r2.String() != "2" {
			t.Errorf("r2 = %q, want %q", r2.String(), "2")
		}
		if loadCount != 2 {
			t.Errorf("loadCount after second unnamed script = %d, want 2", loadCount)
		}
	})

	t.Run("CrossOrdinaryRealm", func(t *testing.T) {
		var vm ekuma.VM
		r2 := vm.NewRealm()
		var mainMod *ekuma.Module
		var gotReferrer *ekuma.Module
		var gotReferrerName string
		var gotRealm *ekuma.Realm
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			gotReferrer = req.Referrer
			gotReferrerName = req.ReferrerName
			gotRealm = req.Realm
			return req.Realm.ParseModule(ctx, "./dep.mjs", `export const ok = true;`)
		})

		// Create a dynamic Function with [[ScriptOrModule]] = null in ordinary realm r2.
		setupScript, err := r2.ParseScript(ctx, "setup.js", `Promise.resolve('return import("./dep.mjs")').then(Function)`)
		if err != nil {
			t.Fatal(err)
		}
		pVal, err := setupScript.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		st, otherFn := pVal.PromiseState()
		if st != ekuma.PromiseFulfilled {
			t.Fatalf("r2 setup promise = %v, %v", st, otherFn)
		}
		if err := vm.Global().Set(ctx, "otherRealmFn", otherFn); err != nil {
			t.Fatal(err)
		}

		mainMod, err = vm.ParseModule(ctx, "main.mjs", `
			const ns = await otherRealmFn();
			globalThis.ok = ns.ok;
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := mainMod.Evaluate(ctx)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("Evaluate promise = %v, %v", st, r)
		}
		if gotReferrer != mainMod || gotReferrerName != "main.mjs" || gotRealm != vm.InitialRealm() {
			t.Errorf("loader got referrer=%v name=%q realm==initial:%t, want main.mjs in initial realm",
				gotReferrer, gotReferrerName, gotRealm == vm.InitialRealm())
		}
	})

	t.Run("ShadowRealmIsolation", func(t *testing.T) {
		var vm ekuma.VM
		type loadRecord struct {
			referrer     *ekuma.Module
			referrerName string
			isInitial    bool
			specifier    string
		}
		var loads []loadRecord
		var srInnerMod *ekuma.Module
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loads = append(loads, loadRecord{
				referrer:     req.Referrer,
				referrerName: req.ReferrerName,
				isInitial:    req.Realm == vm.InitialRealm(),
				specifier:    req.Specifier,
			})
			switch req.Specifier {
			case "./sr-eval-dep.mjs":
				return req.Realm.ParseModule(ctx, "./sr-eval-dep.mjs", `export const fromShadow = (globalThis.outerMarker === undefined);`)
			case "./sr-mod.mjs":
				m, err := req.Realm.ParseModule(ctx, "./sr-mod.mjs", `
					export function runInner(cb) {
						Promise.resolve('return import("./sr-inner-dep.mjs")').then(Function).then(async dyn => {
							const a = await dyn();
							const b = await dyn();
							cb(a.v + ":" + (a === b));
						});
					}
					export function callOuter(wrappedOuter) {
						const r = wrappedOuter();
						return r;
					}
				`)
				srInnerMod = m
				return m, err
			case "./sr-inner-dep.mjs":
				return req.Realm.ParseModule(ctx, "./sr-inner-dep.mjs", `export const v = 7;`)
			case "./outer-dep.mjs":
				return req.Realm.ParseModule(ctx, "./outer-dep.mjs", `export const v = 13;`)
			default:
				return nil, fmt.Errorf("unexpected specifier %q", req.Specifier)
			}
		})

		mainMod, err := vm.ParseModule(ctx, "main.mjs", `
			globalThis.outerMarker = true;
			const sr = new ShadowRealm();

			// 1. import() inside ShadowRealm.prototype.evaluate must NOT inherit main.mjs.
			const runEval = sr.evaluate('cb => { import("./sr-eval-dep.mjs").then(m => cb(m.fromShadow)); }');
			const r1 = await new Promise(resolve => runEval(resolve));

			// 2. Null-ScriptOrModule Function inside a ShadowRealm module still resolves
			// against that ShadowRealm module and hits its [[LoadedModules]] cache.
			const runInner = await sr.importValue("./sr-mod.mjs", "runInner");
			const r2 = await new Promise(resolve => runInner(resolve));

			// 3. Outer null-ScriptOrModule Function called from inside a ShadowRealm module
			// via a wrapped function must NOT inherit the ShadowRealm module as referrer.
			const outerNullFn = (await Promise.resolve('return () => { import("./outer-dep.mjs"); return "called"; }').then(Function))();
			const callOuter = await sr.importValue("./sr-mod.mjs", "callOuter");
			const r3 = callOuter(outerNullFn);

			globalThis.result = r1 + "|" + r2 + "|" + r3;
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := mainMod.Evaluate(ctx)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("Evaluate promise = %v, %v", st, r)
		}
		got, err := vm.Global().Get(ctx, "result")
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "true|7:true|called" {
			t.Errorf("result = %q, want %q", got.String(), "true|7:true|called")
		}

		// Verify loader calls:
		// 0: ./sr-eval-dep.mjs -> nil referrer, shadow realm (not initial)
		// 1: ./sr-mod.mjs -> nil referrer, shadow realm
		// 2: ./sr-inner-dep.mjs -> srInnerMod referrer ("./sr-mod.mjs"), shadow realm, loaded once
		// 3: ./outer-dep.mjs -> nil referrer (did not leak srInnerMod), initial realm
		if len(loads) != 4 {
			t.Fatalf("loads = %d, want 4 (%+v)", len(loads), loads)
		}
		if loads[0].specifier != "./sr-eval-dep.mjs" || loads[0].referrer != nil || loads[0].referrerName != "" || loads[0].isInitial {
			t.Errorf("loads[0] = %+v, want ./sr-eval-dep.mjs with nil referrer in shadow realm", loads[0])
		}
		if loads[2].specifier != "./sr-inner-dep.mjs" || loads[2].referrer != srInnerMod || loads[2].referrerName != "./sr-mod.mjs" || loads[2].isInitial {
			t.Errorf("loads[2] = %+v, want ./sr-inner-dep.mjs with referrer ./sr-mod.mjs in shadow realm", loads[2])
		}
		if loads[3].specifier != "./outer-dep.mjs" || loads[3].referrer != nil || loads[3].referrerName != "" || !loads[3].isInitial {
			t.Errorf("loads[3] = %+v, want ./outer-dep.mjs with nil referrer in initial realm", loads[3])
		}
	})
}

func TestImportDeferActiveSyncAncestor(t *testing.T) {
	ctx := t.Context()

	t.Run("SyncCycleNoTLA", func(t *testing.T) {
		var vm ekuma.VM
		var logs []string
		l := newMemoryModules(&vm, map[string]string{
			"./main.mjs": `import "./a.mjs"; log("main"); throw new Error("boom");`,
			"./a.mjs":    `import defer * as b from "./b.mjs"; log("a"); export const v = 42;`,
			"./b.mjs":    `import "./main.mjs"; log("b");`,
		})
		if err := vm.Global().Set(ctx, "log", vm.FuncOf("log", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			logs = append(logs, args[0].String())
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}

		pMain := l.evaluate(t, "./main.mjs")
		stMain, reasonMain := pMain.PromiseState()
		if stMain != ekuma.PromiseRejected {
			t.Errorf("main.mjs promise = %v, want rejected", stMain)
		}
		wantLogs := []string{"a", "main"}
		if !slices.Equal(logs, wantLogs) {
			t.Errorf("logs = %v, want %v", logs, wantLogs)
		}
		// Per GatherAsynchronousTransitiveDependencies step 7, a.mjs stops at evaluating
		// main.mjs and includes it in its evaluation list, joining main.mjs's SCC and
		// sharing its [[EvaluationError]].
		pA := l.evaluate(t, "./a.mjs")
		if st, r := pA.PromiseState(); st != ekuma.PromiseRejected || !r.Equal(reasonMain) {
			t.Errorf("a.mjs promise = %v (%v), want rejected with main.mjs error %v", st, r, reasonMain)
		}
	})

	t.Run("SyncCycleWithTransitiveTLA", func(t *testing.T) {
		var vm ekuma.VM
		var logs []string
		l := newMemoryModules(&vm, map[string]string{
			"./main.mjs": `import "./a.mjs"; import "./tla.mjs"; log("main");`,
			"./a.mjs":    `import defer * as b from "./b.mjs"; log("a");`,
			"./b.mjs":    `import "./main.mjs"; log("b");`,
			"./tla.mjs":  `log("tla-start"); await 0; log("tla-end");`,
		})
		if err := vm.Global().Set(ctx, "log", vm.FuncOf("log", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			logs = append(logs, args[0].String())
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}

		pMain := l.evaluate(t, "./main.mjs")
		if st, r := pMain.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("main.mjs promise = %v (%v), want fulfilled", st, r)
		}
		wantLogs := []string{"a", "tla-start", "tla-end", "main"}
		if !slices.Equal(logs, wantLogs) {
			t.Errorf("logs = %v, want %v", logs, wantLogs)
		}
	})

	t.Run("CacheInvalidatedWhenLinkedBecomesEvaluating", func(t *testing.T) {
		var vm ekuma.VM
		var logs []string
		l := newMemoryModules(&vm, map[string]string{
			"./main.mjs": `import defer * as d from "./d.mjs"; import "./x.mjs"; log("main");`,
			"./x.mjs":    `import "./c.mjs"; import "./tla.mjs"; log("x");`,
			"./c.mjs":    `import defer * as d from "./d.mjs"; log("c");`,
			"./d.mjs":    `import "./x.mjs"; log("d");`,
			"./tla.mjs":  `log("tla-start"); await 0; log("tla-end");`,
		})
		if err := vm.Global().Set(ctx, "log", vm.FuncOf("log", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			logs = append(logs, args[0].String())
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}

		pMain := l.evaluate(t, "./main.mjs")
		if st, r := pMain.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("main.mjs promise = %v (%v), want fulfilled", st, r)
		}
		// main.mjs collects tla.mjs through d -> x -> tla before x enters, so tla starts
		// first; once x is evaluating, c's deferred import of d must stop at x instead of
		// reusing the stale cache entry for d.
		wantLogs := []string{"tla-start", "c", "tla-end", "x", "main"}
		if !slices.Equal(logs, wantLogs) {
			t.Errorf("logs = %v, want %v", logs, wantLogs)
		}
	})
}

func TestGetActiveScriptOrModuleHostAndShadowRealmBoundaries(t *testing.T) {
	ctx := t.Context()

	t.Run("HostReentrancyBoundary", func(t *testing.T) {
		var vm ekuma.VM
		r2 := vm.NewRealm()

		type loadRecord struct {
			referrer     *ekuma.Module
			referrerName string
			realm        *ekuma.Realm
			specifier    string
		}
		var loads []loadRecord
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loads = append(loads, loadRecord{
				referrer:     req.Referrer,
				referrerName: req.ReferrerName,
				realm:        req.Realm,
				specifier:    req.Specifier,
			})
			if req.Realm == r2 {
				return req.Realm.ParseModule(ctx, "./dep.mjs", `export const origin = "r2";`)
			}
			return req.Realm.ParseModule(ctx, "./dep.mjs", `export const origin = "r1";`)
		})

		var r2Promise ekuma.Value
		host := vm.FuncOf("host", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			v, err := r2.Global().Call(ctx, "eval", `import("./dep.mjs")`)
			if err != nil {
				return nil, err
			}
			r2Promise = v
			return nil, nil
		})
		if err := vm.Global().Set(ctx, "host", host); err != nil {
			t.Fatal(err)
		}

		callerMod, err := vm.ParseModule(ctx, "caller.mjs", `
			const r1Dep = await import("./dep.mjs");
			host();
			globalThis.r1Origin = r1Dep.origin;
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := callerMod.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("caller.mjs promise = %v (%v), want fulfilled", st, r)
		}
		st, r2NS := r2Promise.PromiseState()
		if st != ekuma.PromiseFulfilled {
			t.Fatalf("r2 import promise = %v (%v), want fulfilled", st, r2NS)
		}
		r2Origin, err := r2NS.Get(ctx, "origin")
		if err != nil {
			t.Fatal(err)
		}
		if r2Origin.String() != "r2" {
			t.Errorf("r2 origin = %q, want %q", r2Origin.String(), "r2")
		}
		if len(loads) != 2 {
			t.Fatalf("loads = %d, want 2 (%+v)", len(loads), loads)
		}
		if loads[1].realm != r2 || loads[1].referrer != nil || loads[1].referrerName != "" {
			t.Errorf("second load = %+v, want realm=r2, referrer=nil, referrerName=\"\"", loads[1])
		}
	})

	t.Run("ShadowRealmNativeAndBoundBoundary", func(t *testing.T) {
		var vm ekuma.VM
		type loadRecord struct {
			referrer     *ekuma.Module
			referrerName string
			isInitial    bool
			specifier    string
		}
		var loads []loadRecord
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loads = append(loads, loadRecord{
				referrer:     req.Referrer,
				referrerName: req.ReferrerName,
				isInitial:    req.Realm == vm.InitialRealm(),
				specifier:    req.Specifier,
			})
			switch req.Specifier {
			case "./x.mjs":
				return req.Realm.ParseModule(ctx, "./x.mjs", `export const v = 1;`)
			case "./sr-mod.mjs":
				return req.Realm.ParseModule(ctx, "./sr-mod.mjs", `
					export function trigger(wrappedEval) {
						const r = wrappedEval();
						return r;
					}
				`)
			case "./from-sr-eval.mjs":
				return req.Realm.ParseModule(ctx, "./from-sr-eval.mjs", `export const v = 2;`)
			default:
				return nil, fmt.Errorf("unexpected specifier %q", req.Specifier)
			}
		})

		outerMod, err := vm.ParseModule(ctx, "outer.mjs", `
			const sr = new ShadowRealm();
			const srCall = sr.evaluate("Function.prototype.call.bind(Function.prototype.call)");
			srCall(eval, undefined, 'void import("./x.mjs")');

			const trigger = await sr.importValue("./sr-mod.mjs", "trigger");
			const boundSrEval = ShadowRealm.prototype.evaluate.bind(
				sr,
				'import("./from-sr-eval.mjs").then(() => 123); undefined;'
			);
			trigger(boundSrEval);
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := outerMod.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("outer.mjs promise = %v (%v), want fulfilled", st, r)
		}

		var sawX, sawFromSrEval bool
		for _, rec := range loads {
			switch rec.specifier {
			case "./x.mjs":
				sawX = true
				if !rec.isInitial || rec.referrer != nil || rec.referrerName != "" {
					t.Errorf("./x.mjs load = %+v, want initial realm with null referrer", rec)
				}
			case "./from-sr-eval.mjs":
				sawFromSrEval = true
				if rec.isInitial || rec.referrer != nil || rec.referrerName != "" {
					t.Errorf("./from-sr-eval.mjs load = %+v, want shadow realm with null referrer", rec)
				}
			}
		}
		if !sawX || !sawFromSrEval {
			t.Errorf("missing expected loads: sawX=%t sawFromSrEval=%t (loads=%+v)", sawX, sawFromSrEval, loads)
		}
	})
}

func TestModuleEvaluateWhileRunning(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	target, err := vm.ParseModule(ctx, "target", "globalThis.ran=true")
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	var calls []string
	check := func(name string) {
		calls = append(calls, name)
		v, err := target.Evaluate(canceled)
		if !v.IsUndefined() || !errors.Is(err, ekuma.ErrRunning) {
			t.Errorf("%s: Evaluate = %v, %v", name, v, err)
		}
	}
	dep := vm.NewSyntheticModule("dep", nil)
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		check("loader")
		return dep, nil
	})
	vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
		check("meta")
		return nil
	})
	vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) { check("rejection") })
	f := vm.FuncOf("f", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) { check("func"); return nil, nil })
	if err := vm.Global().Set(ctx, "f", f); err != nil {
		t.Fatal(err)
	}
	main, err := vm.ParseModule(ctx, "main", "import 'dep'; void import.meta; f(); Promise.reject(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := main.Evaluate(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"loader", "meta", "func", "rejection"}) {
		t.Errorf("callbacks = %v", calls)
	}
	if v, err := vm.Global().Get(ctx, "ran"); err != nil || !v.IsUndefined() {
		t.Errorf("ran = %v, %v", v, err)
	}
	if p, err := target.Evaluate(ctx); err != nil {
		t.Error(err)
	} else if state, v := p.PromiseState(); state != ekuma.PromiseFulfilled {
		t.Errorf("evaluation = %v, %v", state, v)
	}
}

func TestImportDeferDuringCycle(t *testing.T) {
	for _, prefix := range []string{"", "await 0;"} {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"a":              "import 'b'; import defer * as ns from './sync_dep.mjs'; " + prefix + " globalThis.result=ns.x;",
			"b":              "import 'a';",
			"./sync_dep.mjs": "export const x=42;",
		})
		if got := l.run(t, "b"); got.Int() != 42 {
			t.Errorf("result = %v", got)
		}
		if !l.evaluate(t, "a").Equal(l.evaluate(t, "b")) {
			t.Error("cycle members returned different promises")
		}
	}
}
