// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hajimehoshi/ekuma"
)

type ctxKey struct{}

func withTag(ctx context.Context, tag string) context.Context {
	return context.WithValue(ctx, ctxKey{}, tag)
}

func tagOf(ctx context.Context) string {
	if ctx == nil {
		return "<nil>"
	}
	v, _ := ctx.Value(ctxKey{}).(string)
	return v
}

// TestCallbackContextPropagation verifies that Func, SetModuleLoader, SetImportMeta,
// and SetUnhandledRejection receive the active context from the enclosing Go call.
func TestCallbackContextPropagation(t *testing.T) {
	t.Run("Func variants and entry points", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()

		record := func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			// Verify the callback can forward ctx into reentrant Value operations.
			if len(args) > 0 && args[0].Type() == ekuma.TypeObject {
				v, err := args[0].Get(ctx, "label")
				if err != nil {
					return nil, err
				}
				return tagOf(ctx) + ":" + v.String(), nil
			}
			return tagOf(ctx), nil
		}

		if err := vm.Global().Set(t.Context(), "vmFunc", vm.FuncOf("vmFunc", record)); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "realmFunc", r.FuncOf("realmFunc", record)); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "valueOfFunc", vm.ValueOf(ekuma.Func(record))); err != nil {
			t.Fatal(err)
		}
		// Unnamed underlying function type accepted by ValueOf.
		if err := vm.Global().Set(t.Context(), "rawFunc", vm.ValueOf(record)); err != nil {
			t.Fatal(err)
		}

		// Evaluate
		v, err := runScript(withTag(t.Context(), "eval"), &vm, "eval",
			`[vmFunc({label: "a"}), realmFunc(), valueOfFunc(), rawFunc()].join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "eval:a,eval,eval,eval"; got != want {
			t.Errorf("Evaluate: got %q, want %q", got, want)
		}

		// Value.Invoke & Value.Call
		fn, err := vm.Global().Get(t.Context(), "vmFunc")
		if err != nil {
			t.Fatal(err)
		}
		if v, err := fn.Invoke(withTag(t.Context(), "invoke")); err != nil || v.String() != "invoke" {
			t.Errorf("Invoke: got %q, %v, want %q, nil", v, err, "invoke")
		}
		if v, err := vm.Global().Call(withTag(t.Context(), "call"), "rawFunc"); err != nil || v.String() != "call" {
			t.Errorf("Call: got %q, %v, want %q, nil", v, err, "call")
		}

		// Value.Get (getter) & Value.Set (setter) & Value.InstanceOf (Symbol.hasInstance)
		obj, err := runScript(t.Context(), &vm, "obj", `
			var lastSet;
			var o = {
				get prop() { return vmFunc(); },
				set prop(x) { lastSet = vmFunc() + ":" + x; },
				[Symbol.hasInstance]() { lastSet = vmFunc(); return true; },
			};
			o;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := obj.Get(withTag(t.Context(), "getter"), "prop"); err != nil || v.String() != "getter" {
			t.Errorf("Get: got %q, %v, want %q, nil", v, err, "getter")
		}
		if err := obj.Set(withTag(t.Context(), "setter"), "prop", 7); err != nil {
			t.Fatal(err)
		}
		if got, want := run(t, &vm, `lastSet`), "setter:7"; got != want {
			t.Errorf("Set: got %q, want %q", got, want)
		}
		if ok, err := obj.InstanceOf(withTag(t.Context(), "instanceof"), obj); err != nil || !ok {
			t.Errorf("InstanceOf: got %v, %v, want true, nil", ok, err)
		}
		if got, want := run(t, &vm, `lastSet`), "instanceof"; got != want {
			t.Errorf("InstanceOf tag: got %q, want %q", got, want)
		}
	})

	t.Run("SetModuleLoader and SetImportMeta", func(t *testing.T) {
		var vm ekuma.VM
		var loaderTags []string
		var metaTags []string

		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loaderTags = append(loaderTags, req.Specifier+"="+tagOf(ctx))
			switch req.Specifier {
			case "dep":
				return vm.ParseModule(ctx, "dep", `export const metaUrl = import.meta.url;`)
			case "cfg.json":
				// Forward ctx into ParseJSONModule.
				return vm.ParseJSONModule(ctx, "cfg.json", `{"ok": true}`)
			case "dyn":
				return vm.ParseModule(ctx, "dyn", `export const v = import.meta.tag;`)
			case "shadow":
				return req.Realm.ParseModule(ctx, "shadow", `export const v = import.meta.tag;`)
			default:
				return nil, errors.New("unknown: " + req.Specifier)
			}
		})
		vm.SetImportMeta(func(ctx context.Context, m *ekuma.Module) map[string]any {
			tag := tagOf(ctx)
			metaTags = append(metaTags, m.Name()+"="+tag)
			// Verify reentrant VM operation using ctx inside SetImportMeta.
			v, err := vm.Global().Get(ctx, "prefix")
			if err != nil {
				t.Errorf("SetImportMeta Get: %v", err)
			}
			return map[string]any{
				"url": v.String() + m.Name(),
				"tag": tag,
			}
		})

		if err := vm.Global().Set(t.Context(), "prefix", "app://"); err != nil {
			t.Fatal(err)
		}

		m, err := vm.ParseModule(t.Context(), "main", `
			import { metaUrl } from "dep";
			import cfg from "cfg.json" with { type: "json" };
			export const out = metaUrl + ":" + cfg.ok;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.LoadRequestedModules(withTag(t.Context(), "load")); err != nil {
			t.Fatal(err)
		}
		p, err := m.Evaluate(withTag(t.Context(), "mod-eval"))
		if err != nil {
			t.Fatal(err)
		}
		if st, reason := p.PromiseState(); st != ekuma.PromiseFulfilled {
			t.Fatalf("module state = %v (%v), want fulfilled", st, reason)
		}
		ns, err := m.Namespace(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		out, err := ns.Get(t.Context(), "out")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "app://dep:true"; got != want {
			t.Errorf("out = %q, want %q", got, want)
		}

		// Dynamic import() and ShadowRealm.prototype.importValue.
		dynP, err := runScript(withTag(t.Context(), "dyn-import"), &vm, "dyn", `import("dyn").then(m => m.v)`)
		if err != nil {
			t.Fatal(err)
		}
		if st, val := dynP.PromiseState(); st != ekuma.PromiseFulfilled || val.String() != "dyn-import" {
			t.Errorf("dynamic import: got %v (%v), want fulfilled (dyn-import)", st, val)
		}

		srP, err := runScript(withTag(t.Context(), "shadow-import"), &vm, "sr", `new ShadowRealm().importValue("shadow", "v")`)
		if err != nil {
			t.Fatal(err)
		}
		if st, val := srP.PromiseState(); st != ekuma.PromiseFulfilled || val.String() != "shadow-import" {
			t.Errorf("ShadowRealm.importValue: got %v (%v), want fulfilled (shadow-import)", st, val)
		}

		wantLoader := []string{"dep=load", "cfg.json=load", "dyn=dyn-import", "shadow=shadow-import"}
		if !slices.Equal(loaderTags, wantLoader) {
			t.Errorf("loader tags = %v, want %v", loaderTags, wantLoader)
		}
		wantMeta := []string{"dep=mod-eval", "dyn=dyn-import", "shadow=shadow-import"}
		if !slices.Equal(metaTags, wantMeta) {
			t.Errorf("import.meta tags = %v, want %v", metaTags, wantMeta)
		}
	})

	t.Run("SetUnhandledRejection", func(t *testing.T) {
		var vm ekuma.VM
		var got []string
		vm.SetUnhandledRejection(func(ctx context.Context, promise, reason ekuma.Value) {
			msg, err := reason.Get(ctx, "message")
			if err != nil {
				t.Errorf("reason.Get(message): %v", err)
				return
			}
			got = append(got, tagOf(ctx)+":"+msg.String())
		})

		if _, err := runScript(withTag(t.Context(), "script"), &vm, "rej", `Promise.reject(new Error("e1"))`); err != nil {
			t.Fatal(err)
		}

		_, res := vm.NewPromise()
		errVal, err := runScript(t.Context(), &vm, "err", `new Error("e2")`)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Reject(withTag(t.Context(), "resolver"), errVal); err != nil {
			t.Fatal(err)
		}

		if want := []string{"script:e1", "resolver:e2"}; !slices.Equal(got, want) {
			t.Errorf("unhandled rejections = %v, want %v", got, want)
		}
	})
}

// TestCallbackContextNestedAndRestore checks that nested reentrant calls propagate the
// innermost context and restore the outer context on normal return and JavaScript exceptions.
func TestCallbackContextNestedAndRestore(t *testing.T) {
	var vm ekuma.VM
	var rejectionTag string
	vm.SetUnhandledRejection(func(ctx context.Context, _, _ ekuma.Value) {
		rejectionTag = tagOf(ctx)
	})

	tag := vm.FuncOf("tag", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		return tagOf(ctx), nil
	})
	withInner := vm.FuncOf("withInner", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		innerTag := args[0].String()
		innerCtx := withTag(ctx, innerTag)
		return args[1].Invoke(innerCtx)
	})
	for name, fn := range map[string]ekuma.Value{
		"tag":       tag,
		"withInner": withInner,
	} {
		if err := vm.Global().Set(t.Context(), name, fn); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("nested calls, exception, and unhandled rejection", func(t *testing.T) {
		v, err := runScript(withTag(t.Context(), "outer"), &vm, "nested", `
			const log = [];
			log.push(tag());
			log.push(withInner("inner1", () => {
				const a = tag();
				const b = withInner("inner2", () => tag());
				const c = tag();
				// Rejection created inside inner1 is reported at the outermost boundary.
				Promise.reject("r");
				return [a, b, c].join("/");
			}));
			log.push(tag());
			try {
				withInner("inner-throw", () => {
					log.push(tag());
					throw new Error("x");
				});
			} catch {}
			log.push(tag());
			log.join(",");
		`)
		if err != nil {
			t.Fatal(err)
		}
		want := "outer,inner1/inner2/inner1,outer,inner-throw,outer"
		if got := v.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if rejectionTag != "outer" {
			t.Errorf("rejectionTag = %q, want %q", rejectionTag, "outer")
		}
	})
}

// TestCallbackContextAsyncJobBoundaries verifies that callbacks running in drained async jobs
// receive the draining call's context (not the originating call's context), while
// VM.WithContinuationData continues to preserve registration-time continuation data.
func TestCallbackContextAsyncJobBoundaries(t *testing.T) {
	t.Run("promise reaction across outer calls", func(t *testing.T) {
		var vm ekuma.VM
		setUpContinuationData(t, &vm)

		var observedCtxTag string
		var observedCont any
		var reentrantErr error
		probe := vm.FuncOf("probe", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			observedCtxTag = tagOf(ctx)
			observedCont = vm.ContinuationData()
			// Must succeed using the draining call's live ctx even though the originating ctx is canceled.
			_, reentrantErr = vm.Global().Get(ctx, "p")
			return nil, reentrantErr
		})
		if err := vm.Global().Set(t.Context(), "probe", probe); err != nil {
			t.Fatal(err)
		}

		p, res := vm.NewPromise()
		if err := vm.Global().Set(t.Context(), "p", p); err != nil {
			t.Fatal(err)
		}

		ctx1, cancel1 := context.WithCancel(withTag(t.Context(), "origin-call"))
		if _, err := runScript(ctx1, &vm, "register", `run("origin-cont", () => p.then(() => probe()))`); err != nil {
			t.Fatal(err)
		}
		// Cancel the originating call's context before draining the reaction in a later call.
		cancel1()

		ctx2 := withTag(t.Context(), "drain-call")
		vm.WithContinuationData("drain-cont", func() {
			if err := res.Resolve(ctx2, 42); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
		})

		if reentrantErr != nil {
			t.Errorf("reentrant Get failed: %v", reentrantErr)
		}
		if observedCtxTag != "drain-call" {
			t.Errorf("ctx tag = %q, want %q", observedCtxTag, "drain-call")
		}
		if observedCont != "origin-cont" {
			t.Errorf("continuation data = %v, want %q", observedCont, "origin-cont")
		}
	})

	t.Run("Atomics.waitAsync and AwaitJobs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			var jobTag, rejTag string
			probe := vm.FuncOf("probe", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
				jobTag = tagOf(ctx)
				return nil, nil
			})
			if err := vm.Global().Set(t.Context(), "probe", probe); err != nil {
				t.Fatal(err)
			}
			vm.SetUnhandledRejection(func(ctx context.Context, _, _ ekuma.Value) {
				rejTag = tagOf(ctx)
			})

			ctx1, cancel1 := context.WithCancel(withTag(t.Context(), "setup-call"))
			if _, err := runScript(ctx1, &vm, "wait", `
				const ia = new Int32Array(new SharedArrayBuffer(4));
				Atomics.waitAsync(ia, 0, 0, 1).value.then(() => {
					probe();
					throw new Error("wait-rej");
				});
			`); err != nil {
				t.Fatal(err)
			}
			cancel1()

			ran, err := vm.AwaitJobs(withTag(t.Context(), "await-call"))
			if err != nil || !ran {
				t.Fatalf("AwaitJobs = %t, %v, want true, nil", ran, err)
			}
			if jobTag != "await-call" {
				t.Errorf("job ctx tag = %q, want %q", jobTag, "await-call")
			}
			if rejTag != "await-call" {
				t.Errorf("rejection ctx tag = %q, want %q", rejTag, "await-call")
			}
		})
	})

	t.Run("FinalizationRegistry cleanup drained in AwaitJobs", func(t *testing.T) {
		var vm ekuma.VM
		setUpContinuationData(t, &vm)

		var cleanupCtxTag string
		var cleanupCont any
		record := vm.FuncOf("record", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			cleanupCtxTag = tagOf(ctx)
			cleanupCont = vm.ContinuationData()
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "record", record); err != nil {
			t.Fatal(err)
		}

		ctx1, cancel1 := context.WithCancel(withTag(t.Context(), "reg-call"))
		if _, err := runScript(ctx1, &vm, "reg", `
			run("reg-cont", () => {
				globalThis.reg = new FinalizationRegistry(() => record());
			});
			reg.register({}, 1);
		`); err != nil {
			t.Fatal(err)
		}
		cancel1()

		deadline := time.Now().Add(10 * time.Second)
		for {
			runtime.GC()
			ran, err := vm.AwaitJobs(withTag(t.Context(), "gc-drain"))
			if err != nil {
				t.Fatalf("AwaitJobs: %v", err)
			}
			if ran {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("AwaitJobs: no cleanup became pending")
			}
			time.Sleep(time.Millisecond)
		}
		if cleanupCtxTag != "gc-drain" {
			t.Errorf("cleanup ctx tag = %q, want %q", cleanupCtxTag, "gc-drain")
		}
		if cleanupCont != "reg-cont" {
			t.Errorf("cleanup continuation data = %v, want %q", cleanupCont, "reg-cont")
		}
	})
}

// TestCallbackContextCancellation checks cancellation semantics when callbacks forward
// their ctx to reentrant calls or when the outer ctx is canceled before rejection reports.
func TestCallbackContextCancellation(t *testing.T) {
	t.Run("reentrant call with canceled ctx inside SetUnhandledRejection", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("canceled in rejection handler")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			var diag string
			var calls int
			vm.SetUnhandledRejection(func(cbCtx context.Context, _, reason ekuma.Value) {
				calls++
				cancel(cause)
				synctest.Wait()
				// Non-JS diagnostic inspection still works after cancellation.
				diag = (&ekuma.ScriptError{Value: reason}).Error()
				// Reentrant Value.Get using cbCtx unwinds the callback and aborts remaining reports.
				_, _ = reason.Get(cbCtx, "stack")
			})

			_, err := runScript(ctx, &vm, "rej", `Promise.reject(new Error("boom")); Promise.reject(new Error("second"))`)
			if !errors.Is(err, cause) {
				t.Errorf("Evaluate err = %v, want %v", err, cause)
			}
			if calls != 1 {
				t.Errorf("rejection callback calls = %d, want 1", calls)
			}
			if !strings.Contains(diag, "Error: boom") {
				t.Errorf("ScriptError.Error() = %q, want Error: boom", diag)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	})

	t.Run("outer ctx canceled before unhandled rejection notification", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("canceled before reports")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				cancel(cause)
				synctest.Wait()
				return nil, nil
			})); err != nil {
				t.Fatal(err)
			}

			var called bool
			vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
				called = true
			})

			// No JS loop runs after stop(), so the interruption is first polled before rejection reporting.
			_, err := runScript(ctx, &vm, "rej", `Promise.reject("x"); stop()`)
			if !errors.Is(err, cause) {
				t.Errorf("Evaluate err = %v, want %v", err, cause)
			}
			if called {
				t.Error("unhandled rejection callback ran after outer context was canceled")
			}
		})
	})

	t.Run("first rejection callback cancels ctx before second report", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("stop between reports")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			var calls int
			vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
				calls++
				cancel(cause)
				synctest.Wait()
			})

			_, err := runScript(ctx, &vm, "rej", `Promise.reject("a"); Promise.reject("b")`)
			if !errors.Is(err, cause) {
				t.Errorf("Evaluate err = %v, want %v", err, cause)
			}
			if calls != 1 {
				t.Errorf("rejection callback calls = %d, want 1", calls)
			}
		})
	})

	t.Run("cancel during only unhandled rejection", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("stop on last report")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			var calls int
			vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
				calls++
				cancel(cause)
				synctest.Wait()
			})

			_, err := runScript(ctx, &vm, "rej", `Promise.reject("only")`)
			if !errors.Is(err, cause) {
				t.Errorf("Evaluate err = %v, want %v", err, cause)
			}
			if calls != 1 {
				t.Errorf("rejection callback calls = %d, want 1", calls)
			}
		})
	})

	t.Run("ignored child interruption inside SetUnhandledRejection", func(t *testing.T) {
		var vm ekuma.VM
		childCause := errors.New("child canceled in rejection")
		childCtx, childCancel := context.WithCancelCause(t.Context())
		childCancel(childCause)

		var calls int
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
			calls++
			if v, err := vm.Global().Get(childCtx, "Object"); !errors.Is(err, childCause) || !v.IsUndefined() {
				t.Errorf("Get = %v, %v, want undefined, %v", v, err, childCause)
			}
		})

		_, err := runScript(t.Context(), &vm, "rej", `Promise.reject("a"); Promise.reject("b")`)
		if !errors.Is(err, childCause) {
			t.Errorf("Evaluate err = %v, want %v", err, childCause)
		}
		if calls != 1 {
			t.Errorf("rejection callback calls = %d, want 1", calls)
		}
	})

	t.Run("reentrant call with canceled ctx inside SetImportMeta", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("canceled in import.meta")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			vm.SetImportMeta(func(cbCtx context.Context, m *ekuma.Module) map[string]any {
				cancel(cause)
				synctest.Wait()
				_, _ = vm.Global().Get(cbCtx, "Object")
				return map[string]any{"url": m.Name()}
			})

			m, err := vm.ParseModule(t.Context(), "meta.js", `export function getMeta() { return import.meta.url; }`)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Evaluate(t.Context()); err != nil {
				t.Fatal(err)
			}
			ns, err := m.Namespace(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ns.Call(ctx, "getMeta"); !errors.Is(err, cause) {
				t.Errorf("Call(getMeta) err = %v, want %v", err, cause)
			}
			checkUnusable(t, func() { ns.Call(t.Context(), "getMeta") })
		})
	})

	t.Run("reentrant ParseJSONModule with canceled ctx inside SetModuleLoader", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("canceled in loader")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			vm.SetModuleLoader(func(cbCtx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				cancel(cause)
				synctest.Wait()
				return vm.ParseJSONModule(cbCtx, req.Specifier, `{}`)
			})

			m, err := vm.ParseModule(t.Context(), "main", `import data from "d.json" with { type: "json" }; export { data };`)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.LoadRequestedModules(ctx); !errors.Is(err, cause) {
				t.Errorf("LoadRequestedModules err = %v, want %v", err, cause)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	})
}

// lateContext is a context made by [context.WithCancelCause] whose functions registered with
// [context.AfterFunc] have not run when they are stopped, as when their goroutine is late.
type lateContext struct {
	context.Context
	done chan struct{}
}

// newLateContext returns a lateContext and the function that cancels it.
func newLateContext(parent context.Context) (*lateContext, context.CancelCauseFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	c := &lateContext{
		Context: ctx,
		done:    make(chan struct{}),
	}
	closeDone := sync.OnceFunc(func() { close(c.done) })
	return c, func(cause error) {
		cancel(cause)
		closeDone()
	}
}

// Done returns a channel of c's own, so that [context.AfterFunc] uses [lateContext.AfterFunc].
func (c *lateContext) Done() <-chan struct{} {
	return c.done
}

// AfterFunc never calls f.
func (c *lateContext) AfterFunc(f func()) (stop func() bool) {
	return func() bool { return true }
}

// TestCallbackContextDoneOnReturn verifies that a callback whose ctx is done when it returns
// stops the call with the cause of ctx, without running more JavaScript, even when the
// interruption that ctx requests is not visible yet.
func TestCallbackContextDoneOnReturn(t *testing.T) {
	funcTests := []struct {
		name   string
		result func(ctx context.Context) (any, error)
	}{
		{
			name: "the error of ctx",
			result: func(ctx context.Context) (any, error) {
				return nil, ctx.Err()
			},
		},
		{
			name: "a value",
			result: func(context.Context) (any, error) {
				return "ok", nil
			},
		},
	}
	for _, tt := range funcTests {
		t.Run("Func returns "+tt.name, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("canceled in Func")
			ctx, cancel := newLateContext(t.Context())
			defer cancel(nil)

			stop := vm.FuncOf("stop", func(cbCtx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
				cancel(cause)
				return tt.result(cbCtx)
			})
			if err := vm.Global().Set(t.Context(), "stop", stop); err != nil {
				t.Fatal(err)
			}

			v, err := runScript(ctx, &vm, "stop.js", `var returned = false, caught = false, finalized = false;
(function () {
	try {
		stop();
		returned = true;
	} catch (e) {
		caught = true;
		return "caught";
	} finally {
		finalized = true;
	}
})();`)
			if err != cause {
				t.Errorf("Evaluate err = %v, want %v", err, cause)
			}
			if !v.IsUndefined() {
				t.Errorf("Evaluate value = %v, want undefined", v)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}

	t.Run("SetModuleLoader for a static import", func(t *testing.T) {
		var vm ekuma.VM
		cause := errors.New("canceled in loader")
		ctx, cancel := newLateContext(t.Context())
		defer cancel(nil)

		vm.SetModuleLoader(func(cbCtx context.Context, _ ekuma.ModuleRequest) (*ekuma.Module, error) {
			cancel(cause)
			return nil, cbCtx.Err()
		})
		m, err := vm.ParseModule(t.Context(), "main.js", `import "dep.js";`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(ctx); err != cause {
			t.Errorf("Evaluate err = %v, want %v", err, cause)
		}
	})

	t.Run("SetModuleLoader for import()", func(t *testing.T) {
		var vm ekuma.VM
		cause := errors.New("canceled in loader")
		ctx, cancel := newLateContext(t.Context())
		defer cancel(nil)

		vm.SetModuleLoader(func(cbCtx context.Context, _ ekuma.ModuleRequest) (*ekuma.Module, error) {
			cancel(cause)
			return nil, cbCtx.Err()
		})
		_, err := runScript(ctx, &vm, "main.js", `var caught = false;
import("dep.js").catch(() => { caught = true; });`)
		if err != cause {
			t.Errorf("Evaluate err = %v, want %v", err, cause)
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("SetImportMeta", func(t *testing.T) {
		var vm ekuma.VM
		cause := errors.New("canceled in import.meta")
		ctx, cancel := newLateContext(t.Context())
		defer cancel(nil)

		vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
			cancel(cause)
			return map[string]any{"partial": true}
		})
		m, err := vm.ParseModule(t.Context(), "meta.js", `export function meta() { return import.meta; }`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(t.Context()); err != nil {
			t.Fatal(err)
		}
		ns, err := m.Namespace(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ns.Call(ctx, "meta"); err != cause {
			t.Errorf("Call(meta) err = %v, want %v", err, cause)
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("SetUnhandledRejection single rejection", func(t *testing.T) {
		var vm ekuma.VM
		cause := errors.New("canceled in unhandled rejection")
		ctx, cancel := newLateContext(t.Context())
		defer cancel(nil)

		var calls int
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
			calls++
			cancel(cause)
		})

		if _, err := runScript(ctx, &vm, "rej.js", `Promise.reject("only")`); err != cause {
			t.Errorf("Evaluate err = %v, want %v", err, cause)
		}
		if calls != 1 {
			t.Errorf("rejection callback calls = %d, want 1", calls)
		}
	})

	t.Run("SetUnhandledRejection batch stops subsequent reports", func(t *testing.T) {
		var vm ekuma.VM
		cause := errors.New("canceled in unhandled rejection batch")
		ctx, cancel := newLateContext(t.Context())
		defer cancel(nil)

		var calls int
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {
			calls++
			cancel(cause)
		})

		if _, err := runScript(ctx, &vm, "rej.js", `Promise.reject("a"); Promise.reject("b")`); err != cause {
			t.Errorf("Evaluate err = %v, want %v", err, cause)
		}
		if calls != 1 {
			t.Errorf("rejection callback calls = %d, want 1", calls)
		}
	})
}

func TestCallbackChildInterruption(t *testing.T) {
	t.Run("SetModuleLoader returns foreign Module", func(t *testing.T) {
		var vm, otherVM ekuma.VM
		foreignMod, err := otherVM.ParseModule(t.Context(), "foreign.js", `export const x = 1;`)
		if err != nil {
			t.Fatal(err)
		}
		childCause := errors.New("child canceled in loader")
		childCtx, childCancel := context.WithCancelCause(t.Context())
		childCancel(childCause)

		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			if v, err := vm.Global().Get(childCtx, "Object"); !errors.Is(err, childCause) || !v.IsUndefined() {
				t.Errorf("Get = %v, %v, want undefined, %v", v, err, childCause)
			}
			return foreignMod, nil
		})

		m, err := vm.ParseModule(t.Context(), "main.js", `import "dep.js";`)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.LoadRequestedModules(t.Context()); !errors.Is(err, childCause) {
			t.Errorf("LoadRequestedModules err = %v, want %v", err, childCause)
		}
	})

	t.Run("SetModuleLoader returns foreign ScriptError", func(t *testing.T) {
		var vm, otherVM ekuma.VM
		foreignVal := otherVM.ValueOf(map[string]any{"x": 1})
		childCause := errors.New("child canceled in loader error")
		childCtx, childCancel := context.WithCancelCause(t.Context())
		childCancel(childCause)

		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			if v, err := vm.Global().Get(childCtx, "Object"); !errors.Is(err, childCause) || !v.IsUndefined() {
				t.Errorf("Get = %v, %v, want undefined, %v", v, err, childCause)
			}
			return nil, &ekuma.ScriptError{Value: foreignVal}
		})

		m, err := vm.ParseModule(t.Context(), "main.js", `import "dep.js";`)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.LoadRequestedModules(t.Context()); !errors.Is(err, childCause) {
			t.Errorf("LoadRequestedModules err = %v, want %v", err, childCause)
		}
	})

	t.Run("SetImportMeta returns invalid and foreign values", func(t *testing.T) {
		var vm, otherVM ekuma.VM
		foreignVal := otherVM.ValueOf(map[string]any{"x": 1})
		childCause := errors.New("child canceled in import.meta")
		childCtx, childCancel := context.WithCancelCause(t.Context())
		childCancel(childCause)

		vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
			if v, err := vm.Global().Get(childCtx, "Object"); !errors.Is(err, childCause) || !v.IsUndefined() {
				t.Errorf("Get = %v, %v, want undefined, %v", v, err, childCause)
			}
			return map[string]any{
				"bad":     struct{}{},
				"foreign": foreignVal,
			}
		})

		m, err := vm.ParseModule(t.Context(), "meta.js", `export function getMeta() { return import.meta.url; }`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(t.Context()); err != nil {
			t.Fatal(err)
		}
		ns, err := m.Namespace(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ns.Call(t.Context(), "getMeta"); !errors.Is(err, childCause) {
			t.Errorf("Call(getMeta) err = %v, want %v", err, childCause)
		}
		checkUnusable(t, func() { vm.Global() })
	})
}

func TestConvertInterrupt(t *testing.T) {
	const count = 110_000
	bigSlice := make([]any, count)
	for i := range bigSlice {
		bigSlice[i] = i
	}
	bigMap := make(map[string]any, count)
	for i := range count {
		bigMap["k"+strconv.Itoa(i)] = i
	}

	payloads := []struct {
		name string
		val  any
	}{
		{
			name: "slice",
			val:  bigSlice,
		},
		{
			name: "map",
			val:  bigMap,
		},
	}

	for _, payload := range payloads {
		for _, op := range []string{"Set", "SetWithValueKey", "SetIndex", "Call", "Invoke", "New", "Resolve", "Reject"} {
			t.Run(op+"/"+payload.name, func(t *testing.T) {
				var vm ekuma.VM
				obj, err := runScript(t.Context(), &vm, "obj", `({ fn(x) { return x; } })`)
				if err != nil {
					t.Fatal(err)
				}
				fn, err := runScript(t.Context(), &vm, "fn", `(function(x) { this.x = x; return x; })`)
				if err != nil {
					t.Fatal(err)
				}
				cause := errors.New("canceled during conversion")
				ekuma.InterruptVM(&vm, cause)
				ctx := t.Context()
				switch op {
				case "Set":
					err = obj.Set(ctx, "prop", payload.val)
				case "SetWithValueKey":
					err = obj.SetWithValueKey(ctx, vm.ValueOf("prop"), payload.val)
				case "SetIndex":
					err = obj.SetIndex(ctx, 0, payload.val)
				case "Call":
					_, err = obj.Call(ctx, "fn", payload.val)
				case "Invoke":
					_, err = fn.Invoke(ctx, payload.val)
				case "New":
					_, err = fn.New(ctx, payload.val)
				case "Resolve":
					_, res := vm.NewPromise()
					err = res.Resolve(ctx, payload.val)
				case "Reject":
					_, res := vm.NewPromise()
					err = res.Reject(ctx, payload.val)
				}
				if !errors.Is(err, cause) {
					t.Errorf("%s(%s) err = %v, want %v", op, payload.name, err, cause)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		}
	}
}

func TestOuterContextCancelAcrossReentrantDistinctContext(t *testing.T) {
	t.Run("StandardCancelNoLoops", func(t *testing.T) {
		var vm ekuma.VM
		outerCause := errors.New("outer context canceled")
		outerCtx, outerCancel := context.WithCancelCause(t.Context())
		defer outerCancel(nil)

		var innerAfterCancel, outerAfterCancel bool
		cancelOuter := vm.FuncOf("cancelOuter", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			outerCancel(outerCause)
			return "ok", nil
		})
		markInner := vm.FuncOf("markInner", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			innerAfterCancel = true
			return nil, nil
		})
		markOuter := vm.FuncOf("markOuter", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			outerAfterCancel = true
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "cancelOuter", cancelOuter); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "markInner", markInner); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "markOuter", markOuter); err != nil {
			t.Fatal(err)
		}
		innerFn, err := runScript(t.Context(), &vm, "inner.js", `(function() { cancelOuter(); markInner(); return 1; })`)
		if err != nil {
			t.Fatal(err)
		}
		enter := vm.FuncOf("enter", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return innerFn.Invoke(context.Background())
		})
		if err := vm.Global().Set(t.Context(), "enter", enter); err != nil {
			t.Fatal(err)
		}

		_, err = runScript(outerCtx, &vm, "outer.js", `enter(); markOuter(); 42`)
		if !errors.Is(err, outerCause) {
			t.Errorf("Evaluate err = %v, want %v", err, outerCause)
		}
		if innerAfterCancel {
			t.Error("inner JS continued after outer context canceled")
		}
		if outerAfterCancel {
			t.Error("outer JS continued after outer context canceled")
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("SequentialReentrantAfterOuterCancel", func(t *testing.T) {
		var vm ekuma.VM
		outerCause := errors.New("outer canceled before second reentrant call")
		outerCtx, outerCancel := context.WithCancelCause(t.Context())
		defer outerCancel(nil)

		var secondRan bool
		markSecond := vm.FuncOf("markSecond", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			secondRan = true
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "markSecond", markSecond); err != nil {
			t.Fatal(err)
		}
		secondScript, err := vm.ParseScript(t.Context(), "second.js", `markSecond(); 1`)
		if err != nil {
			t.Fatal(err)
		}
		host := vm.FuncOf("host", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			outerCancel(outerCause)
			_, err := secondScript.Evaluate(context.Background())
			return nil, err
		})
		if err := vm.Global().Set(t.Context(), "host", host); err != nil {
			t.Fatal(err)
		}

		_, err = runScript(outerCtx, &vm, "outer.js", `host(); 42`)
		if !errors.Is(err, outerCause) {
			t.Errorf("Evaluate err = %v, want %v", err, outerCause)
		}
		if secondRan {
			t.Error("second reentrant script ran after outer context canceled")
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("LateContextDuringReentrantRun", func(t *testing.T) {
		var vm ekuma.VM
		outerCause := errors.New("late outer context canceled")
		outerCtx, outerCancel := newLateContext(t.Context())
		defer outerCancel(nil)

		var innerContinued bool
		cancelOuter := vm.FuncOf("cancelOuter", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			outerCancel(outerCause)
			return nil, nil
		})
		markInner := vm.FuncOf("markInner", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			innerContinued = true
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "cancelOuter", cancelOuter); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "markInner", markInner); err != nil {
			t.Fatal(err)
		}
		innerScript, err := vm.ParseScript(t.Context(), "inner.js", `cancelOuter(); markInner(); 1`)
		if err != nil {
			t.Fatal(err)
		}
		host := vm.FuncOf("host", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return innerScript.Evaluate(context.Background())
		})
		if err := vm.Global().Set(t.Context(), "host", host); err != nil {
			t.Fatal(err)
		}

		_, err = runScript(outerCtx, &vm, "outer.js", `host(); 42`)
		if !errors.Is(err, outerCause) {
			t.Errorf("Evaluate err = %v, want %v", err, outerCause)
		}
		if innerContinued {
			t.Error("inner JS continued after late outer context canceled")
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("LateContextDuringReentrantParse", func(t *testing.T) {
		largeSrc := "var x = 0;\n" + strings.Repeat("x += 1;\n", 10000)
		for _, kind := range []string{"ParseScript", "ParseModule"} {
			t.Run(kind, func(t *testing.T) {
				var vm ekuma.VM
				outerCause := errors.New("late outer context canceled during " + kind)
				outerCtx, outerCancel := newLateContext(t.Context())
				defer outerCancel(nil)

				var polls int
				restore := ekuma.SetParsePollHook(func() {
					polls++
					if polls == 1 {
						outerCancel(outerCause)
					}
				})
				defer restore()

				host := vm.FuncOf("host", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					if kind == "ParseScript" {
						_, err := vm.ParseScript(context.Background(), "big.js", largeSrc)
						return nil, err
					}
					_, err := vm.ParseModule(context.Background(), "big.mjs", largeSrc)
					return nil, err
				})
				if err := vm.Global().Set(t.Context(), "host", host); err != nil {
					t.Fatal(err)
				}

				_, err := runScript(outerCtx, &vm, "outer.js", `host(); 42`)
				if !errors.Is(err, outerCause) {
					t.Errorf("Evaluate err = %v, want %v", err, outerCause)
				}
				if polls == 0 {
					t.Error("parse poll hook was never invoked")
				}
				checkUnusable(t, func() { vm.Global() })
			})
		}
	})

	t.Run("GoexitDuringParsePoisonsVM", func(t *testing.T) {
		largeSrc := "var x = 0;\n" + strings.Repeat("x += 1;\n", 10000)
		for _, kind := range []string{"ParseScript", "ParseModule"} {
			t.Run(kind, func(t *testing.T) {
				var vm ekuma.VM
				restore := ekuma.SetParsePollHook(func() {
					runtime.Goexit()
				})
				defer restore()

				done := make(chan struct{})
				go func() {
					defer close(done)
					if kind == "ParseScript" {
						_, _ = vm.ParseScript(t.Context(), "big.js", largeSrc)
					} else {
						_, _ = vm.ParseModule(t.Context(), "big.mjs", largeSrc)
					}
				}()
				<-done

				checkUnusable(t, func() { vm.Global() })
			})
		}
	})

	t.Run("ValueErrorPrecedenceAndUnboundParse", func(t *testing.T) {
		var vm ekuma.VM
		outerCause := errors.New("outer canceled")
		outerCtx, outerCancel := newLateContext(t.Context())
		defer outerCancel(nil)

		var gotValueErr error
		host := vm.FuncOf("host", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			outerCancel(outerCause)
			_, gotValueErr = ekuma.Undefined().Get(context.Background(), "x")
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "host", host); err != nil {
			t.Fatal(err)
		}

		_, err := runScript(outerCtx, &vm, "outer.js", `host()`)
		if !errors.Is(err, outerCause) {
			t.Errorf("Evaluate err = %v, want %v", err, outerCause)
		}
		if _, ok := errors.AsType[*ekuma.ValueError](gotValueErr); !ok {
			t.Errorf("Undefined.Get err = %v, want *ekuma.ValueError", gotValueErr)
		}
		if _, err := ekuma.ParseUnboundScript(t.Context(), "u.js", "1 + 2"); err != nil {
			t.Errorf("ParseUnboundScript err = %v, want nil", err)
		}
		if _, err := ekuma.ParseUnboundModule(t.Context(), "u.mjs", "export const x = 1;"); err != nil {
			t.Errorf("ParseUnboundModule err = %v, want nil", err)
		}
	})
}

func TestLegacyCallerArgumentsHostBoundary(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	host := vm.FuncOf("host", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		return vm.Global().Call(ctx, "probe")
	})
	if err := vm.Global().Set(ctx, "host", host); err != nil {
		t.Fatal(err)
	}

	v, err := runScript(ctx, &vm, "legacy-boundary.js", `
		var results = {};
		function inner(x) {
			results.innerCallerIsProbe = (inner.caller === probe);
			results.innerArg0 = inner.arguments[0];
		}
		function probe() {
			results.outerCaller = outer.caller;
			results.outerArgs = outer.arguments;
			results.probeCaller = probe.caller;
			inner("INNER");
			return "ok";
		}
		function outer(secret) {
			return host();
		}
		function grandOuter() {
			return outer("SECRET");
		}
		grandOuter();
		[
			results.outerCaller === null,
			results.outerArgs === null,
			results.probeCaller === null,
			results.innerCallerIsProbe === true,
			results.innerArg0 === "INNER",
		].join(",");
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true,true,true"; got != want {
		t.Errorf("results = %q, want %q", got, want)
	}
}

func TestFieldInitNoTailCallRuntime(t *testing.T) {
	testCases := []struct {
		name string
		src  string
	}{
		{
			name: "InstanceField",
			src: `
				function sloppyCaller() {
					const k = "x" + "";
					class C {
						[k] = probe();
					}
					new C();
				}
				sloppyCaller();
			`,
		},
		{
			name: "StaticField",
			src: `
				function sloppyCaller() {
					const k = "x" + "";
					class C {
						static [k] = probe();
					}
				}
				sloppyCaller();
			`,
		},
		{
			name: "InstanceAccessor",
			src: `
				function sloppyCaller() {
					const k = "x" + "";
					class C {
						accessor [k] = probe();
					}
					new C();
				}
				sloppyCaller();
			`,
		},
		{
			name: "StaticAccessor",
			src: `
				function sloppyCaller() {
					const k = "x" + "";
					class C {
						static accessor [k] = probe();
					}
				}
				sloppyCaller();
			`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			src := `
				var observedCaller = "unset";
				var observedStack = "";
				function probe() {
					observedCaller = probe.caller;
					observedStack = new Error("boom").stack;
					return 1;
				}
			` + tc.src + `
				[observedCaller === null, observedStack].join("|");
			`
			v, err := runScript(t.Context(), &vm, "fieldinit.js", src)
			if err != nil {
				t.Fatalf("runScript: %v", err)
			}
			parts := strings.SplitN(v.String(), "|", 2)
			if len(parts) != 2 {
				t.Fatalf("unexpected result %q", v.String())
			}
			if parts[0] != "true" {
				t.Errorf("probe.caller === null: got %s, want true", parts[0])
			}
			// Stack must include probe, the field initializer frame, and sloppyCaller.
			stack := parts[1]
			probeIdx := strings.Index(stack, "probe")
			sloppyIdx := strings.Index(stack, "sloppyCaller")
			if probeIdx < 0 || sloppyIdx < 0 || sloppyIdx <= probeIdx {
				t.Fatalf("unexpected stack:\n%s", stack)
			}
			between := strings.Count(stack[probeIdx:sloppyIdx], "\n")
			if between < 2 {
				t.Errorf("expected initializer frame between probe and sloppyCaller in stack:\n%s", stack)
			}
		})
	}
}
