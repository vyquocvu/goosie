// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
	"weak"

	"github.com/hajimehoshi/ekuma"
)

func TestModuleNamespaceRealm(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	m, err := vm.ParseModule(ctx, "dep", `export const name = "length"`)
	if err != nil {
		t.Fatal(err)
	}
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return m, nil
	})
	importer := func() weak.Pointer[ekuma.Realm] {
		r := vm.NewRealm()
		for _, src := range []string{`import.defer("dep")`, `import("dep")`} {
			p, err := runScriptInRealm(ctx, r, "import", src)
			if err != nil {
				t.Fatal(err)
			}
			state, ns := p.PromiseState()
			if state != ekuma.PromiseFulfilled {
				t.Fatalf("%s: %v, %v", src, state, ns)
			}
			if ekuma.ObjectCreationRealm(ns) != vm.InitialRealm() {
				t.Errorf("%s returned a namespace outside the module realm", src)
			}
		}
		return weak.Make(r)
	}()
	runtime.GC()
	if importer.Value() != nil {
		t.Error("cached namespaces retained the importing realm")
	}
	ns, err := m.Namespace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name, err := ns.Get(ctx, "name")
	if err != nil {
		t.Fatal(err)
	}
	if ekuma.ObjectCreationRealm(name) != vm.InitialRealm() {
		t.Error("namespace export was localized outside the module realm")
	}
}

func TestModuleEvaluationAndMetaRealm(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	m, err := vm.ParseModule(ctx, "dep", `
		void import.meta;
		await Promise.resolve();
		export const v = 42;
	`)
	if err != nil {
		t.Fatal(err)
	}
	var importerRealm weak.Pointer[ekuma.Realm]
	vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if req.Realm == importerRealm.Value() {
			return m, nil
		}
		return req.Realm.ParseModule(ctx, req.Specifier, `
			void import.meta;
			await Promise.resolve();
			export const v = 42;
		`)
	})
	importer := func() weak.Pointer[ekuma.Realm] {
		r := vm.NewRealm()
		importerRealm = weak.Make(r)
		p, err := runScriptInRealm(ctx, r, "imp", `
			const sr = new ShadowRealm();
			Promise.all([import("dep"), import.defer("dep"), sr.importValue("dep", "v")]);
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := vm.AwaitJobs(ctx); err != nil {
			t.Fatal(err)
		}
		state, res := p.PromiseState()
		if state != ekuma.PromiseFulfilled {
			t.Fatalf("imports did not fulfill: %v, %v", state, res)
		}
		return weak.Make(r)
	}()
	for range 3 {
		runtime.GC()
	}
	if importer.Value() != nil {
		t.Error("module evaluation capabilities or metadata retained the importing realm")
	}
	runtime.KeepAlive(m)
	runtime.KeepAlive(&vm)
}

func TestShortIdentifierSourceLifetime(t *testing.T) {
	var vm ekuma.VM
	source := func() weak.Pointer[byte] {
		src := "({qz: 1, zqxname: 2})" + strings.Repeat(" ", 16<<20)
		if _, err := vm.ParseScript(t.Context(), "keys", src); err != nil {
			t.Fatal(err)
		}
		return weak.Make(unsafe.StringData(src))
	}()
	runtime.GC()
	if source.Value() != nil {
		t.Error("interned identifiers retained the script source")
	}
	runtime.KeepAlive(&vm)
}

func TestEvalAndFunctionCacheCallerLifetime(t *testing.T) {
	ctx := t.Context()

	for _, tc := range []struct {
		name string
		code string
	}{
		{
			name: "control",
			code: `other.ref = new other.WeakRef(globalThis);`,
		},
		{
			name: "cross-realm indirect eval",
			code: `other.ref = new other.WeakRef(globalThis); other.eval("1+1");`,
		},
		{
			name: "cross-realm Function",
			code: `other.ref = new other.WeakRef(globalThis); other.Function("return 1")();`,
		},
		{
			name: "cross-realm direct eval via Function",
			code: `other.ref = new other.WeakRef(globalThis); other.Function("return eval('1+1')")();`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			initial := vm.InitialRealm()
			wRealm := func() weak.Pointer[ekuma.Realm] {
				r := vm.NewRealm()
				if err := r.Global().Set(ctx, "other", initial.Global()); err != nil {
					t.Fatal(err)
				}
				if _, err := runScriptInRealm(ctx, r, "temp.js", tc.code); err != nil {
					t.Fatal(err)
				}
				return weak.Make(r)
			}()
			for range 5 {
				runtime.GC()
			}
			ref, err := initial.Global().Get(ctx, "ref")
			if err != nil {
				t.Fatal(err)
			}
			deref, err := ref.Call(ctx, "deref")
			if err != nil {
				t.Fatal(err)
			}
			if !deref.IsUndefined() {
				t.Errorf("%s: JS WeakRef retained temporary realm global", tc.name)
			}
			if wRealm.Value() != nil {
				t.Errorf("%s: Go weak.Pointer retained temporary realm", tc.name)
			}
			runtime.KeepAlive(&vm)
		})
	}

	t.Run("same-realm direct eval IIFE", func(t *testing.T) {
		var vm ekuma.VM
		wSrc := func() weak.Pointer[byte] {
			src := strings.Repeat("// pad\n", 4000) + `(function() { let x = 40; return eval("x + 2"); })()`
			sc, err := vm.ParseScript(ctx, "direct.js", src)
			if err != nil {
				t.Fatal(err)
			}
			v, err := sc.Evaluate(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.Int(); got != 42 {
				t.Errorf("direct eval result = %d, want 42", got)
			}
			return weak.Make(unsafe.StringData(src))
		}()
		for range 5 {
			runtime.GC()
		}
		if wSrc.Value() != nil {
			t.Error("same-realm direct eval retained enclosing script source")
		}
		runtime.KeepAlive(&vm)
	})

	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "module indirect eval",
			src:  `(0, eval)("1+1");`,
		},
		{
			name: "module direct eval",
			src:  `const x = 1; eval("x + 1");`,
		},
		{
			name: "module Function",
			src:  `new Function("return 1")();`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			wMod := func() weak.Pointer[ekuma.Module] {
				m, err := vm.ParseModule(ctx, "temp.mjs", tc.src)
				if err != nil {
					t.Fatal(err)
				}
				p, err := m.Evaluate(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := vm.AwaitJobs(ctx); err != nil {
					t.Fatal(err)
				}
				if state, res := p.PromiseState(); state != ekuma.PromiseFulfilled {
					t.Fatalf("module did not fulfill: %v, %v", state, res)
				}
				return weak.Make(m)
			}()
			for range 5 {
				runtime.GC()
			}
			if wMod.Value() != nil {
				t.Errorf("%s: cache retained temporary module", tc.name)
			}
			runtime.KeepAlive(&vm)
		})
	}

	t.Run("eval and Function semantics", func(t *testing.T) {
		var vm ekuma.VM
		dep, err := vm.ParseModule(ctx, "dep.mjs", `export const answer = 42;`)
		if err != nil {
			t.Fatal(err)
		}
		var referrers []string
		vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			referrers = append(referrers, req.ReferrerName)
			return dep, nil
		})
		sc, err := vm.ParseScript(ctx, "caller.js", `
			class Box {
				#x = 10;
				read(s) { return eval(s); }
				second(s) { const y = 5; return eval(s); }
			}
			const b = new Box();
			const r1 = b.read("this.#x + 1");
			const r2 = b.second("this.#x + y");
			const tag = (s) => s;
			const tpl = "tag" + String.fromCharCode(96) + "a" + String.fromCharCode(96);
			const t1 = (0, eval)(tpl);
			const t2 = (0, eval)(tpl);
			const f1 = new Function("tag", "return " + tpl);
			const f2 = new Function("tag", "return " + tpl);
			const ft1 = f1(tag);
			const ft2 = f2(tag);
			Promise.all([
				(0, eval)("import('dep.mjs')").then(m => m.answer),
				new Function("return import('dep.mjs')")().then(m => m.answer),
			]).then(vals => [r1, r2, t1 !== t2, ft1 !== ft2, vals[0], vals[1]].join(","));
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := sc.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := vm.AwaitJobs(ctx); err != nil {
			t.Fatal(err)
		}
		state, res := p.PromiseState()
		if state != ekuma.PromiseFulfilled {
			t.Fatalf("semantics promise did not fulfill: %v, %v", state, res)
		}
		if got, want := res.String(), "11,15,true,true,42,42"; got != want {
			t.Errorf("semantics result = %q, want %q", got, want)
		}
		if len(referrers) == 0 || referrers[0] != "caller.js" {
			t.Errorf("dynamic import referrers = %v, want caller.js", referrers)
		}
	})
}

func TestClosureClassAndUnreadErrorSourceLifetime(t *testing.T) {
	ctx := t.Context()
	padPlain := strings.Repeat("// pad line\r\n", 3000)
	padOversized := strings.Repeat("// oversized eval pad line\n", 5200) // > 128 KiB

	for _, tc := range []struct {
		name     string
		evalMode bool
		expr     string
		verify   func(t *testing.T, vm *ekuma.VM, v ekuma.Value)
	}{
		{
			name: "plain closure",
			expr: `function smallFn() { const s = "😀"; return new Error("boom"); } smallFn`,
			verify: func(t *testing.T, vm *ekuma.VM, v ekuma.Value) {
				ts, err := v.Call(ctx, "toString")
				if err != nil {
					t.Fatal(err)
				}
				wantSrc := `function smallFn() { const s = "😀"; return new Error("boom"); }`
				if got := ts.String(); got != wantSrc {
					t.Errorf("Function.prototype.toString = %q, want %q", got, wantSrc)
				}
				errObj, err := v.Invoke(ctx)
				if err != nil {
					t.Fatal(err)
				}
				stackVal, err := errObj.Get(ctx, "stack")
				if err != nil {
					t.Fatal(err)
				}
				if got := stackVal.String(); !strings.Contains(got, "plain.js:3001:44") {
					t.Errorf("closure stack = %q, want plain.js:3001:44", got)
				}
			},
		},
		{
			name: "plain class with private accessor",
			expr: `(class Box { #v = 1; get #x() { return this.#v; } set #x(n) { this.#v = n; } bump() { this.#x += 2; return this.#x; } })`,
			verify: func(t *testing.T, vm *ekuma.VM, v ekuma.Value) {
				ts, err := v.Call(ctx, "toString")
				if err != nil {
					t.Fatal(err)
				}
				wantSrc := `class Box { #v = 1; get #x() { return this.#v; } set #x(n) { this.#v = n; } bump() { this.#x += 2; return this.#x; } }`
				if got := ts.String(); got != wantSrc {
					t.Errorf("class toString = %q, want %q", got, wantSrc)
				}
				inst, err := v.New(ctx)
				if err != nil {
					t.Fatal(err)
				}
				res, err := inst.Call(ctx, "bump")
				if err != nil {
					t.Fatal(err)
				}
				if got := res.Int(); got != 3 {
					t.Errorf("class private accessor bump() = %d, want 3", got)
				}
			},
		},
		{
			name: "plain unread error",
			expr: `new Error("boom")`,
			verify: func(t *testing.T, vm *ekuma.VM, v ekuma.Value) {
				stackVal, err := v.Get(ctx, "stack")
				if err != nil {
					t.Fatal(err)
				}
				if got := stackVal.String(); !strings.Contains(got, "plain.js:3001:1") {
					t.Errorf("unread error stack = %q, want plain.js:3001:1", got)
				}
			},
		},
		{
			name:     "oversized eval closure",
			evalMode: true,
			expr:     `(() => 7)`,
			verify: func(t *testing.T, vm *ekuma.VM, v ekuma.Value) {
				res, err := v.Invoke(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if got := res.Int(); got != 7 {
					t.Errorf("eval closure result = %d, want 7", got)
				}
			},
		},
		{
			name:     "oversized eval unread error",
			evalMode: true,
			expr:     `new Error("eval-boom")`,
			verify: func(t *testing.T, vm *ekuma.VM, v ekuma.Value) {
				stackVal, err := v.Get(ctx, "stack")
				if err != nil {
					t.Fatal(err)
				}
				if got := stackVal.String(); !strings.Contains(got, "<eval>:5201:1") {
					t.Errorf("eval unread error stack = %q, want <eval>:5201:1", got)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			var kept ekuma.Value
			wSrc := func() weak.Pointer[byte] {
				if !tc.evalMode {
					src := padPlain + tc.expr
					sc, err := vm.ParseScript(ctx, "plain.js", src)
					if err != nil {
						t.Fatal(err)
					}
					v, err := sc.Evaluate(ctx)
					if err != nil {
						t.Fatal(err)
					}
					kept = v
					return weak.Make(unsafe.StringData(src))
				}
				evalSrc := padOversized + tc.expr
				if err := vm.Global().Set(ctx, "evalSrc", vm.ValueOf(evalSrc)); err != nil {
					t.Fatal(err)
				}
				sc, err := vm.ParseScript(ctx, "runner.js", `(() => { const r = (0, eval)(evalSrc); delete globalThis.evalSrc; return r; })()`)
				if err != nil {
					t.Fatal(err)
				}
				v, err := sc.Evaluate(ctx)
				if err != nil {
					t.Fatal(err)
				}
				kept = v
				return weak.Make(unsafe.StringData(evalSrc))
			}()
			for range 5 {
				runtime.GC()
			}
			if wSrc.Value() != nil {
				t.Errorf("%s: retained outer script source", tc.name)
			}
			tc.verify(t, &vm, kept)
			runtime.KeepAlive(&vm)
		})
	}

	t.Run("concurrent unbound script reuse", func(t *testing.T) {
		src := padPlain + `function fail() { const s = "😀"; throw new Error("boom"); } fail`
		unbound, err := ekuma.ParseUnboundScript(ctx, "unbound.js", src)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				var vm ekuma.VM
				sc := vm.BindScript(unbound)
				fn, err := sc.Evaluate(ctx)
				if err != nil {
					t.Errorf("Evaluate: %v", err)
					return
				}
				_, err = fn.Invoke(ctx)
				se, ok := errors.AsType[*ekuma.ScriptError](err)
				if !ok {
					t.Errorf("Invoke err = %T (%v), want *ScriptError", err, err)
					return
				}
				stackVal, err := se.Value.Get(ctx, "stack")
				if err != nil {
					t.Errorf("Get(stack): %v", err)
					return
				}
				if got := stackVal.String(); !strings.Contains(got, "unbound.js:3001:40") {
					t.Errorf("stack = %q, want unbound.js:3001:40", got)
				}
				_ = se.Error()
			})
		}
		wg.Wait()
	})
}

func TestForeignUnusableOperands(t *testing.T) {
	var vm, other ekuma.VM
	buf := other.NewArrayBuffer(nil)
	dep := other.NewDefaultExportSyntheticModule("dep", buf)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := other.AwaitJobs(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkUnusable(t, func() { vm.ValueOf(buf) })
	checkUnusable(t, func() { vm.DetachArrayBuffer(buf) })
	checkUnusable(t, func() { vm.NewSyntheticModule("m", map[string]ekuma.Value{"x": buf}) })
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return dep, nil
	})
	m, err := vm.ParseModule(t.Context(), "main", `import "dep"`)
	if err != nil {
		t.Fatal(err)
	}
	checkUnusable(t, func() { m.LoadRequestedModules(t.Context()) })
	checkUnusable(t, func() { vm.Global() })
}

func TestImportMetaForeignPanicPoisonsVM(t *testing.T) {
	var vm, other ekuma.VM
	foreign := other.Global()
	vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
		return map[string]any{"x": foreign}
	})
	m, err := vm.ParseModule(t.Context(), "meta", `export const v = import.meta.x`)
	if err != nil {
		t.Fatal(err)
	}
	p := recoverHostPanic(func() { m.Evaluate(t.Context()) })
	assertForeignPanic(t, p)
	checkUnusable(t, func() { vm.Global() })
}

func TestNewSyntheticModuleCheckPrecedence(t *testing.T) {
	var vm, unusable, usable ekuma.VM
	bufUnusable := unusable.NewArrayBuffer(nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := unusable.AwaitJobs(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	bufUsable := usable.NewArrayBuffer(nil)

	// Repeat to verify map iteration order never affects which panic fires first.
	for range 20 {
		checkUnusable(t, func() {
			vm.NewSyntheticModule("m", map[string]ekuma.Value{
				"\xff": vm.ValueOf(1),
				"a":    vm.ValueOf(2),
				"z":    bufUnusable,
			})
		})
		p := recoverHostPanic(func() {
			vm.NewSyntheticModule("m", map[string]ekuma.Value{
				"\xff": vm.ValueOf(1),
				"a":    vm.ValueOf(2),
				"z":    bufUsable,
			})
		})
		s, ok := p.(string)
		if !ok || !strings.Contains(s, "another VM") {
			t.Fatalf("NewSyntheticModule panic = %v, want foreign VM panic before UTF-8 validation", p)
		}
	}
}

func TestModuleLoaderForeignAndZeroGuards(t *testing.T) {
	t.Run("CrossVMModuleUnwindsOnlyLoaderVM", func(t *testing.T) {
		var vm, other ekuma.VM
		ctx := t.Context()
		dep := other.NewDefaultExportSyntheticModule("dep", other.ValueOf(1))
		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			return dep, nil
		})
		mainMod, err := vm.ParseModule(ctx, "main", `import "dep"`)
		if err != nil {
			t.Fatal(err)
		}
		cb := other.FuncOf("cb", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			p := recoverHostPanic(func() { _ = mainMod.LoadRequestedModules(ctx) })
			s, ok := p.(string)
			if !ok || !strings.HasPrefix(s, "ekuma:") {
				t.Errorf("panic = %T(%v), want ekuma: string", p, p)
			}
			return nil, nil
		})
		if _, err := cb.Invoke(ctx); err != nil {
			t.Error(err)
		}
		checkUnusable(t, func() { vm.Global() })
		assertVMUsable(t, &other)
	})

	t.Run("LoaderReturnsZeroModule", func(t *testing.T) {
		var vm ekuma.VM
		ctx := t.Context()
		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			return &ekuma.Module{}, nil
		})
		mainMod, err := vm.ParseModule(ctx, "main", `import "dep"`)
		if err != nil {
			t.Fatal(err)
		}
		p := recoverHostPanic(func() { _ = mainMod.LoadRequestedModules(ctx) })
		s, ok := p.(string)
		if !ok || !strings.HasPrefix(s, "ekuma:") {
			t.Errorf("panic = %T(%v), want ekuma: string", p, p)
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("ZeroModuleMethods", func(t *testing.T) {
		var zero ekuma.Module
		ctx := t.Context()
		for _, tc := range []struct {
			name string
			fn   func()
		}{
			{name: "Name", fn: func() { _ = zero.Name() }},
			{name: "LoadRequestedModules", fn: func() { _ = zero.LoadRequestedModules(ctx) }},
			{name: "Link", fn: func() { _ = zero.Link(ctx) }},
			{name: "Evaluate", fn: func() { _, _ = zero.Evaluate(ctx) }},
			{name: "Namespace", fn: func() { _, _ = zero.Namespace(ctx) }},
		} {
			p := recoverHostPanic(tc.fn)
			s, ok := p.(string)
			if !ok || !strings.HasPrefix(s, "ekuma:") {
				t.Errorf("(&Module{}).%s panicked with %T(%v), want ekuma: string", tc.name, p, p)
			}
		}
	})
}

func TestNilUnboundProgramGuards(t *testing.T) {
	t.Run("UsableVM", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.InitialRealm()
		for _, tc := range []struct {
			name string
			fn   func()
		}{
			{name: "VM.BindScript", fn: func() { vm.BindScript(nil) }},
			{name: "Realm.BindScript", fn: func() { r.BindScript(nil) }},
			{name: "VM.BindModule", fn: func() { vm.BindModule(nil) }},
			{name: "Realm.BindModule", fn: func() { r.BindModule(nil) }},
		} {
			p := recoverHostPanic(tc.fn)
			s, ok := p.(string)
			if !ok || !strings.HasPrefix(s, "ekuma:") {
				t.Errorf("%s(nil) panicked with %T(%v), want ekuma: string", tc.name, p, p)
			}
		}
	})

	t.Run("UnusableVM", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.InitialRealm()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := vm.AwaitJobs(canceled); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		checkUnusable(t, func() { vm.BindScript(nil) })
		checkUnusable(t, func() { r.BindScript(nil) })
		checkUnusable(t, func() { vm.BindModule(nil) })
		checkUnusable(t, func() { r.BindModule(nil) })
	})
}

func TestUninitializedReceivers(t *testing.T) {
	ctx := t.Context()
	canceled, cancel := context.WithCancelCause(ctx)
	cancel(errors.New("pre-canceled"))

	t.Run("UninitializedRealm", func(t *testing.T) {
		var zero ekuma.Realm
		for _, rCase := range []struct {
			name string
			r    *ekuma.Realm
		}{
			{
				name: "nil",
				r:    nil,
			},
			{
				name: "zero",
				r:    &zero,
			},
		} {
			r := rCase.r
			for _, tc := range []struct {
				name string
				fn   func()
			}{
				{
					name: "Global",
					fn:   func() { _ = r.Global() },
				},
				{
					name: "ValueOf",
					fn:   func() { _ = r.ValueOf(1) },
				},
				{
					name: "FuncOf",
					fn: func() {
						_ = r.FuncOf("f", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) { return nil, nil })
					},
				},
				{
					name: "NewArrayBuffer",
					fn:   func() { _ = r.NewArrayBuffer(nil) },
				},
				{
					name: "NewPromise",
					fn:   func() { _, _ = r.NewPromise() },
				},
				{
					name: "ParseScript",
					fn:   func() { _, _ = r.ParseScript(ctx, "a.js", "1") },
				},
				{
					name: "ParseScriptCanceled",
					fn:   func() { _, _ = r.ParseScript(canceled, "a.js", "1") },
				},
				{
					name: "BindScript",
					fn:   func() { _ = r.BindScript(nil) },
				},
				{
					name: "ParseModule",
					fn:   func() { _, _ = r.ParseModule(ctx, "a.mjs", "export default 1;") },
				},
				{
					name: "ParseModuleCanceled",
					fn:   func() { _, _ = r.ParseModule(canceled, "a.mjs", "export default 1;") },
				},
				{
					name: "BindModule",
					fn:   func() { _ = r.BindModule(nil) },
				},
				{
					name: "ParseJSONModule",
					fn:   func() { _, _ = r.ParseJSONModule(ctx, "a.json", "1") },
				},
				{
					name: "ParseJSONModuleCanceled",
					fn:   func() { _, _ = r.ParseJSONModule(canceled, "a.json", "1") },
				},
				{
					name: "NewSyntheticModule",
					fn:   func() { _ = r.NewSyntheticModule("m", nil) },
				},
				{
					name: "NewDefaultExportSyntheticModule",
					fn:   func() { _ = r.NewDefaultExportSyntheticModule("m", ekuma.Undefined()) },
				},
			} {
				p := recoverHostPanic(tc.fn)
				if p != "ekuma: uninitialized Realm" {
					t.Errorf("(%s Realm).%s panicked with %T(%v), want %q", rCase.name, tc.name, p, p, "ekuma: uninitialized Realm")
				}
			}
		}
	})

	t.Run("UninitializedPromiseResolver", func(t *testing.T) {
		var zero ekuma.PromiseResolver
		for _, rCase := range []struct {
			name string
			r    *ekuma.PromiseResolver
		}{
			{
				name: "nil",
				r:    nil,
			},
			{
				name: "zero",
				r:    &zero,
			},
		} {
			r := rCase.r
			for _, tc := range []struct {
				name string
				fn   func()
			}{
				{
					name: "Resolve",
					fn:   func() { _ = r.Resolve(ctx, 1) },
				},
				{
					name: "ResolveCanceled",
					fn:   func() { _ = r.Resolve(canceled, 1) },
				},
				{
					name: "Reject",
					fn:   func() { _ = r.Reject(ctx, 1) },
				},
				{
					name: "RejectCanceled",
					fn:   func() { _ = r.Reject(canceled, 1) },
				},
			} {
				p := recoverHostPanic(tc.fn)
				if p != "ekuma: uninitialized PromiseResolver" {
					t.Errorf("(%s PromiseResolver).%s panicked with %T(%v), want %q", rCase.name, tc.name, p, p, "ekuma: uninitialized PromiseResolver")
				}
			}
		}
	})

	t.Run("UninitializedScript", func(t *testing.T) {
		var zero ekuma.Script
		for _, sCase := range []struct {
			name string
			s    *ekuma.Script
		}{
			{
				name: "nil",
				s:    nil,
			},
			{
				name: "zero",
				s:    &zero,
			},
		} {
			s := sCase.s
			for _, tc := range []struct {
				name string
				fn   func()
			}{
				{
					name: "Evaluate",
					fn:   func() { _, _ = s.Evaluate(ctx) },
				},
				{
					name: "EvaluateCanceled",
					fn:   func() { _, _ = s.Evaluate(canceled) },
				},
			} {
				p := recoverHostPanic(tc.fn)
				if p != "ekuma: uninitialized Script" {
					t.Errorf("(%s Script).%s panicked with %T(%v), want %q", sCase.name, tc.name, p, p, "ekuma: uninitialized Script")
				}
			}
		}
	})

}

type asScriptError struct {
	se *ekuma.ScriptError
}

func (e asScriptError) Error() string {
	return "wrapped script error"
}

func (e asScriptError) As(target any) bool {
	dst, ok := target.(**ekuma.ScriptError)
	if !ok {
		return false
	}
	*dst = e.se
	return true
}

func TestTransientScriptEvalThenDynamicImportCollectable(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		return vm.ParseModule(ctx, req.Specifier, `
			export const token = { id: "transient-mod" };
			globalThis.modWeak = new WeakRef(token);
		`)
	})

	func() {
		sc, err := vm.ParseScript(ctx, "transient.js", `
			(0, eval)("1 + 1");
			new Function("return 2")();
			import("./dep.mjs");
		`)
		if err != nil {
			t.Fatal(err)
		}
		p, err := sc.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st, r := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("import promise = %v (%v), want fulfilled", st, r)
		}
	}()

	var collected bool
	for range 20 {
		runtime.GC()
		v, err := runScript(ctx, &vm, "check.js", `globalThis.modWeak.deref() === undefined`)
		if err != nil {
			t.Fatal(err)
		}
		if v.Bool() {
			collected = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !collected {
		t.Error("dynamically imported module graph remained pinned after transient script used eval/Function before import()")
	}
}

func TestNestedClosureInDetachedSubTableReleasesSource(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var kept ekuma.Value

	wSrc := func() weak.Pointer[byte] {
		pad := strings.Repeat("// padding line for large script\n", 8000)
		src := pad + `
function outer() {
	class C {
		method() { return "method-ok"; }
	}
	return function inner() {
		const tag = (s) => s[0] + s.raw[0];
		const o = { propKeyLongEnough: "literalValueLongEnoughToAvoidShortString" };
		const re = /patternLongEnoughToCheck/g;
		return o.propKeyLongEnough.length + tag` + "`templateLiteralLongEnough`" + `.length + re.source.length + new C().method().length;
	};
}
outer();
`
		sc, err := vm.ParseScript(ctx, "nested.js", src)
		if err != nil {
			t.Fatal(err)
		}
		v, err := sc.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		kept = v
		return weak.Make(unsafe.StringData(src))
	}()

	for range 10 {
		runtime.GC()
		if wSrc.Value() == nil {
			break
		}
	}
	if wSrc.Value() != nil {
		t.Error("nested closure inside detached SubTable retained root script source")
	}
	res, err := kept.Invoke(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Int() <= 0 {
		t.Errorf("inner() = %d, want > 0", res.Int())
	}
	runtime.KeepAlive(&vm)
}

func TestSingleLineMinifiedClosureReleasesSource(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var kept ekuma.Value
	var wantCol int

	wSrc := func() weak.Pointer[byte] {
		prefix := "const a='😀';" + strings.Repeat("var p=1;", 30000)
		body := `function boom(){throw new Error("x")}`
		suffix := strings.Repeat("var q=2;", 30000)
		src := prefix + body + ";boom;" + suffix
		// Column of `new Error` (1-based code points on line 1).
		newOff := len(prefix) + strings.Index(body, "new Error")
		wantCol = len([]rune(src[:newOff])) + 1

		sc, err := vm.ParseScript(ctx, "minified.js", src)
		if err != nil {
			t.Fatal(err)
		}
		v, err := sc.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		kept = v
		return weak.Make(unsafe.StringData(src))
	}()

	for range 10 {
		runtime.GC()
		if wSrc.Value() == nil {
			break
		}
	}
	if wSrc.Value() != nil {
		t.Error("closure from single-line minified script retained full source")
	}
	_, err := kept.Invoke(ctx)
	var se *ekuma.ScriptError
	if !errors.As(err, &se) {
		t.Fatalf("boom() err = %v, want *ScriptError", err)
	}
	stackVal, err := se.Value.Get(ctx, "stack")
	if err != nil {
		t.Fatal(err)
	}
	wantLoc := fmt.Sprintf("minified.js:1:%d", wantCol)
	if got := stackVal.String(); !strings.Contains(got, wantLoc) {
		t.Errorf("stack = %q, want substring %q", got, wantLoc)
	}
	runtime.KeepAlive(&vm)
}

func TestUnclonedSlicesReleaseBackingBuffers(t *testing.T) {
	ctx := t.Context()

	t.Run("RegExp", func(t *testing.T) {
		var vm ekuma.VM
		var kept ekuma.Value
		wBig := func() weak.Pointer[byte] {
			big := "abcdefghij" + "regexpPatternLiteral" + strings.Repeat("Z", 1<<18)
			if err := vm.Global().Set(ctx, "big", vm.ValueOf(big)); err != nil {
				t.Fatal(err)
			}
			v, err := runScript(ctx, &vm, "re.js", `(() => { const r = new RegExp(big.slice(10, 30), "g"); delete globalThis.big; return r; })()`)
			if err != nil {
				t.Fatal(err)
			}
			kept = v
			return weak.Make(unsafe.StringData(big))
		}()
		for range 10 {
			runtime.GC()
			if wBig.Value() == nil {
				break
			}
		}
		if wBig.Value() != nil {
			t.Error("RegExp constructed from sliced string retained large backing buffer")
		}
		src, err := kept.Get(ctx, "source")
		if err != nil {
			t.Fatal(err)
		}
		if got := src.String(); got != "regexpPatternLiteral" {
			t.Errorf("re.source = %q, want %q", got, "regexpPatternLiteral")
		}
	})

	t.Run("OversizedEval", func(t *testing.T) {
		var vm ekuma.VM
		var kept ekuma.Value
		wBig := func() weak.Pointer[byte] {
			code := "/*" + strings.Repeat("x", 140000) + "*/(() => 99)"
			big := code + strings.Repeat("Y", 1<<18)
			if err := vm.Global().Set(ctx, "big", vm.ValueOf(big)); err != nil {
				t.Fatal(err)
			}
			v, err := runScript(ctx, &vm, "eval.js", fmt.Sprintf(`(() => { const f = (0, eval)(big.slice(0, %d)); delete globalThis.big; return f; })()`, len(code)))
			if err != nil {
				t.Fatal(err)
			}
			kept = v
			return weak.Make(unsafe.StringData(big))
		}()
		for range 10 {
			runtime.GC()
			if wBig.Value() == nil {
				break
			}
		}
		if wBig.Value() != nil {
			t.Error("oversized eval on sliced string retained large backing buffer")
		}
		res, err := kept.Invoke(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Int(); got != 99 {
			t.Errorf("closure() = %d, want 99", got)
		}
	})

	t.Run("DynamicFunction", func(t *testing.T) {
		var vm ekuma.VM
		var kept ekuma.Value
		wBig := func() weak.Pointer[byte] {
			big := "a, b                " + "return a + b + 100; " + strings.Repeat("W", 1<<18)
			if err := vm.Global().Set(ctx, "big", vm.ValueOf(big)); err != nil {
				t.Fatal(err)
			}
			v, err := runScript(ctx, &vm, "fn.js", `(() => { const f = new Function(big.slice(0, 20), big.slice(20, 40)); delete globalThis.big; return f; })()`)
			if err != nil {
				t.Fatal(err)
			}
			kept = v
			return weak.Make(unsafe.StringData(big))
		}()
		for range 10 {
			runtime.GC()
			if wBig.Value() == nil {
				break
			}
		}
		if wBig.Value() != nil {
			t.Error("new Function on sliced strings retained large backing buffer")
		}
		res, err := kept.Invoke(ctx, 2, 3)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Int(); got != 105 {
			t.Errorf("f(2, 3) = %d, want 105", got)
		}
	})

	t.Run("ShadowRealmEvaluate", func(t *testing.T) {
		var vm ekuma.VM
		var kept ekuma.Value
		wBig := func() weak.Pointer[byte] {
			code := "/*" + strings.Repeat("s", 140000) + "*/(() => 77)"
			big := code + strings.Repeat("Q", 1<<18)
			if err := vm.Global().Set(ctx, "big", vm.ValueOf(big)); err != nil {
				t.Fatal(err)
			}
			v, err := runScript(ctx, &vm, "sr.js", fmt.Sprintf(`(() => { const r = new ShadowRealm(); const f = r.evaluate(big.slice(0, %d)); delete globalThis.big; return f; })()`, len(code)))
			if err != nil {
				t.Fatal(err)
			}
			kept = v
			return weak.Make(unsafe.StringData(big))
		}()
		for range 10 {
			runtime.GC()
			if wBig.Value() == nil {
				break
			}
		}
		if wBig.Value() != nil {
			t.Error("ShadowRealm.prototype.evaluate on sliced string retained large backing buffer")
		}
		res, err := kept.Invoke(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Int(); got != 77 {
			t.Errorf("wrapped() = %d, want 77", got)
		}
	})
}

func TestErrorDataClonesStrings(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var kept ekuma.Value

	wBig := func() weak.Pointer[byte] {
		big := "custom-error-message-prefix-0123" + strings.Repeat("E", 1<<18)
		if err := vm.Global().Set(ctx, "big", vm.ValueOf(big)); err != nil {
			t.Fatal(err)
		}
		v, err := runScript(ctx, &vm, "err.js", `(() => {
			const e = new Error(big.slice(0, 32));
			delete globalThis.big;
			return e;
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		kept = v
		return weak.Make(unsafe.StringData(big))
	}()

	for range 10 {
		runtime.GC()
		if wBig.Value() == nil {
			break
		}
	}
	if wBig.Value() != nil {
		t.Error("Error constructed from sliced string retained large backing buffer")
	}
	stack, err := kept.Get(ctx, "stack")
	if err != nil {
		t.Fatal(err)
	}
	if got := stack.String(); !strings.Contains(got, "custom-error-message-prefix-0123") {
		t.Errorf("stack = %q, want message substring", got)
	}
}

func TestObjectTagStringRetention(t *testing.T) {
	ctx := t.Context()

	t.Run("ForeignRealmInlineTag", func(t *testing.T) {
		var vm ekuma.VM
		toString, err := runScript(ctx, &vm, "init.js", `Object.prototype.toString`)
		if err != nil {
			t.Fatal(err)
		}
		foreign := func() weak.Pointer[ekuma.Realm] {
			r := vm.NewRealm()
			obj, err := runScriptInRealm(ctx, r, "foreign.js", `({ [Symbol.toStringTag]: ("0123456789_foreign_realm_custom_tag").slice(1) })`)
			if err != nil {
				t.Fatal(err)
			}
			got, err := toString.Call(ctx, "call", obj)
			if err != nil {
				t.Fatal(err)
			}
			if want := "[object 123456789_foreign_realm_custom_tag]"; got.String() != want {
				t.Errorf("toString.call(obj) = %q, want %q", got.String(), want)
			}
			return weak.Make(r)
		}()
		for range 10 {
			runtime.GC()
			if foreign.Value() == nil {
				break
			}
		}
		if foreign.Value() != nil {
			t.Error("ObjectTagStrings retained foreign realm via inline tag string")
		}
		runtime.KeepAlive(&vm)
	})

	t.Run("HostStringSliceTag", func(t *testing.T) {
		var vm ekuma.VM
		wHuge := func() weak.Pointer[byte] {
			huge := "host_slice_custom_tag_0123456789" + strings.Repeat("H", 4<<20)
			if err := vm.Global().Set(ctx, "tag", vm.ValueOf(huge[:32])); err != nil {
				t.Fatal(err)
			}
			got, err := runScript(ctx, &vm, "tag.js", `(() => {
				const s = Object.prototype.toString.call({ [Symbol.toStringTag]: globalThis.tag });
				delete globalThis.tag;
				return s;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			if want := "[object host_slice_custom_tag_0123456789]"; got.String() != want {
				t.Errorf("toString.call = %q, want %q", got.String(), want)
			}
			return weak.Make(unsafe.StringData(huge))
		}()
		for range 10 {
			runtime.GC()
			if wHuge.Value() == nil {
				break
			}
		}
		if wHuge.Value() != nil {
			t.Error("ObjectTagStrings retained multi-megabyte host string backing buffer")
		}
		runtime.KeepAlive(&vm)
	})
}

func TestSymbolDescriptionRetention(t *testing.T) {
	ctx := t.Context()

	t.Run("HostStringSlice", func(t *testing.T) {
		var vm ekuma.VM
		var keptLocal ekuma.Value
		const sliceLen = 384
		wantDesc := strings.Repeat("host_sym_desc_", 32)[:sliceLen]

		wHuge := func() weak.Pointer[byte] {
			huge := wantDesc + strings.Repeat("S", 4<<20)
			if err := vm.Global().Set(ctx, "sub", vm.ValueOf(huge[:sliceLen])); err != nil {
				t.Fatal(err)
			}
			v, err := runScript(ctx, &vm, "sym.js", `(() => {
				const s1 = Symbol(globalThis.sub);
				globalThis.regSym = Symbol.for(globalThis.sub);
				delete globalThis.sub;
				return s1;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			keptLocal = v
			return weak.Make(unsafe.StringData(huge))
		}()

		for range 10 {
			runtime.GC()
			if wHuge.Value() == nil {
				break
			}
		}
		if wHuge.Value() != nil {
			t.Error("Symbol / Symbol.for retained multi-megabyte host parent string")
		}

		if err := vm.Global().Set(ctx, "expected", vm.ValueOf(wantDesc)); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(ctx, "localSym", keptLocal); err != nil {
			t.Fatal(err)
		}
		ok, err := runScript(ctx, &vm, "check.js", `
			Symbol.for(expected) === regSym &&
			Symbol.keyFor(regSym) === expected &&
			regSym.description === expected &&
			localSym.description === expected
		`)
		if err != nil {
			t.Fatal(err)
		}
		if !ok.Bool() {
			t.Error("Symbol / Symbol.for description or registry lookup mismatch")
		}
		runtime.KeepAlive(keptLocal)
	})

	t.Run("JSConcatSlice", func(t *testing.T) {
		var vm ekuma.VM
		var keptLocal ekuma.Value
		const sliceLen = 384
		wantDesc := strings.Repeat("js_concat_sym_", 32)[:sliceLen]

		wHuge := func() weak.Pointer[byte] {
			v, err := runScript(ctx, &vm, "concat.js", `(() => {
				let s = "js_concat_sym_";
				while (s.length < (4 << 20)) {
					s += s;
				}
				const sub = s.slice(0, 384);
				globalThis.localSym = Symbol(sub);
				globalThis.regSym = Symbol.for(sub);
				return s;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			sym, err := vm.Global().Get(ctx, "localSym")
			if err != nil {
				t.Fatal(err)
			}
			keptLocal = sym
			return weak.Make(unsafe.StringData(v.String()))
		}()

		for range 10 {
			runtime.GC()
			if wHuge.Value() == nil {
				break
			}
		}
		if wHuge.Value() != nil {
			t.Error("Symbol / Symbol.for retained multi-megabyte JS concatenated parent string")
		}

		if err := vm.Global().Set(ctx, "expected", vm.ValueOf(wantDesc)); err != nil {
			t.Fatal(err)
		}
		ok, err := runScript(ctx, &vm, "check.js", `
			Symbol.for(expected) === regSym &&
			Symbol.keyFor(regSym) === expected &&
			regSym.description === expected &&
			localSym.description === expected
		`)
		if err != nil {
			t.Fatal(err)
		}
		if !ok.Bool() {
			t.Error("Symbol / Symbol.for description or registry lookup mismatch")
		}
		runtime.KeepAlive(keptLocal)
	})
}
