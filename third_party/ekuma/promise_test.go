// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma"
)

// TestNewPromiseAsyncFunction checks that an async function awaiting a promise of the host
// resumes, with the continuation data of its await, when the host resolves the promise with the
// result of work done on another goroutine.
func TestNewPromiseAsyncFunction(t *testing.T) {
	var vm ekuma.VM
	setUpContinuationData(t, &vm)
	type result struct {
		resolver *ekuma.PromiseResolver
		body     string
	}
	results := make(chan result)
	fetch := vm.FuncOf("fetch", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		p, res := vm.NewPromise()
		url := args[0].String()
		go func() {
			results <- result{
				resolver: res,
				body:     "body of " + url,
			}
		}()
		return p, nil
	})
	if err := vm.Global().Set(t.Context(), "fetch", fetch); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `
var got;
run("A", async () => {
	const body = await fetch("x");
	got = body + " in " + current();
});`)

	r := <-results
	if err := r.resolver.Resolve(t.Context(), r.body); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got, want := run(t, &vm, `got`), "body of x in A"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPromiseResolverReject(t *testing.T) {
	var vm ekuma.VM
	p, res := vm.NewPromise()
	if err := vm.Global().Set(t.Context(), "p", p); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `
var reason = new TypeError("boom");
var caught;
(async () => {
	try {
		await p;
	} catch (e) {
		caught = e;
	}
})();`)
	reason, err := vm.Global().Get(t.Context(), "reason")
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Reject(t.Context(), reason); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got := run(t, &vm, `caught === reason`); got != "true" {
		t.Errorf("caught === reason: got %s, want true", got)
	}
}

type typedNilPromiseError struct {
	msg string
}

func (e *typedNilPromiseError) Error() string {
	return e.msg
}

type sliceError []byte

func (sliceError) Error() string { return "slice" }

type funcError func() string

func (f funcError) Error() string { return f() }

func TestPromiseResolverRejectError(t *testing.T) {
	ctx := t.Context()

	t.Run("GoErrorAndRealm", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()

		var reportedReason ekuma.Value
		vm.SetUnhandledRejection(func(_ context.Context, _ ekuma.Value, reason ekuma.Value) {
			reportedReason = reason
		})

		sentinel := errors.New("boom")
		wrapped := fmt.Errorf("outer: %w", sentinel)
		p, res := r.NewPromise()
		if err := res.Reject(ctx, wrapped); err != nil {
			t.Fatalf("Reject: %v", err)
		}

		st, reason := p.PromiseState()
		if st != ekuma.PromiseRejected {
			t.Fatalf("PromiseState = %v, want %v", st, ekuma.PromiseRejected)
		}
		rErrorCtor, err := r.Global().Get(ctx, "Error")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := reason.InstanceOf(ctx, rErrorCtor); err != nil || !ok {
			t.Errorf("reason instanceof r.Error = %v, %v, want true, nil", ok, err)
		}
		initialErrorCtor, err := vm.Global().Get(ctx, "Error")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := reason.InstanceOf(ctx, initialErrorCtor); err != nil || ok {
			t.Errorf("reason instanceof vm.Error = %v, %v, want false, nil", ok, err)
		}
		msg, err := reason.Get(ctx, "message")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := msg.String(), wrapped.Error(); got != want {
			t.Errorf("reason.message = %q, want %q", got, want)
		}

		se := &ekuma.ScriptError{
			Value: reason,
		}
		if got := se.Unwrap(); got != wrapped {
			t.Errorf("ScriptError.Unwrap() = %v, want %v", got, wrapped)
		}
		if !errors.Is(se, sentinel) {
			t.Errorf("errors.Is(ScriptError, sentinel) = false, want true")
		}
		if !reportedReason.Equal(reason) {
			t.Errorf("SetUnhandledRejection reason did not match rejected reason")
		}
		if !errors.Is(&ekuma.ScriptError{
			Value: reportedReason,
		}, sentinel) {
			t.Errorf("errors.Is(unhandled rejection, sentinel) = false, want true")
		}
	})

	t.Run("ScriptErrorDirectAndWrapped", func(t *testing.T) {
		var vm ekuma.VM
		val := vm.ValueOf(map[string]any{"code": 42})

		for _, tc := range []struct {
			name string
			err  error
		}{
			{
				name: "Direct",
				err: &ekuma.ScriptError{
					Value: val,
				},
			},
			{
				name: "Joined",
				err: errors.Join((*ekuma.ScriptError)(nil), fmt.Errorf("wrap: %w", &ekuma.ScriptError{
					Value: val,
				})),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p, res := vm.NewPromise()
				pVal, err := runScript(ctx, &vm, "handle.js", `(p) => { p.catch(() => {}); }`)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := pVal.Invoke(ctx, p); err != nil {
					t.Fatal(err)
				}
				if err := res.Reject(ctx, tc.err); err != nil {
					t.Fatalf("Reject: %v", err)
				}
				st, reason := p.PromiseState()
				if st != ekuma.PromiseRejected {
					t.Fatalf("PromiseState = %v, want %v", st, ekuma.PromiseRejected)
				}
				if !reason.Equal(val) {
					t.Errorf("rejected reason did not preserve ScriptError.Value")
				}
			})
		}
	})

	t.Run("WrappedNilScriptError", func(t *testing.T) {
		var vm ekuma.VM
		p, res := vm.NewPromise()
		wrapped := fmt.Errorf("wrap: %w", (*ekuma.ScriptError)(nil))
		if err := res.Reject(ctx, wrapped); err != nil {
			t.Fatal(err)
		}
		_, reason := p.PromiseState()
		se := &ekuma.ScriptError{
			Value: reason,
		}
		if se.Unwrap() != wrapped {
			t.Errorf("rejection did not preserve the wrapper")
		}
	})

	t.Run("NilAndInvalidTypes", func(t *testing.T) {
		var vm ekuma.VM
		p, res := vm.NewPromise()
		vm.SetUnhandledRejection(func(context.Context, ekuma.Value, ekuma.Value) {})
		if err := res.Reject(ctx, nil); err != nil {
			t.Fatalf("Reject(nil): %v", err)
		}
		st, reason := p.PromiseState()
		if st != ekuma.PromiseRejected || !reason.IsNull() {
			t.Errorf("Reject(nil) state=%v reason=%v, want rejected null", st, reason)
		}

		var nilSE *ekuma.ScriptError
		var nilCustom *typedNilPromiseError
		for _, tc := range []struct {
			name string
			fn   func()
		}{
			{
				name: "TypedNilScriptError",
				fn: func() {
					_, r := vm.NewPromise()
					_ = r.Reject(ctx, nilSE)
				},
			},
			{
				name: "TypedNilCustomError",
				fn: func() {
					_, r := vm.NewPromise()
					_ = r.Reject(ctx, nilCustom)
				},
			},
			{
				name: "TypedNilAfterSettle",
				fn: func() {
					_ = res.Reject(ctx, nilCustom)
				},
			},
			{
				name: "ResolveRejectsError",
				fn: func() {
					_, r := vm.NewPromise()
					_ = r.Resolve(ctx, errors.New("boom"))
				},
			},
			{
				name: "ValueOfRejectsError",
				fn: func() {
					vm.ValueOf(errors.New("boom"))
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if p := recoverHostPanic(tc.fn); p == nil {
					t.Errorf("%s did not panic", tc.name)
				}
			})
		}
	})

	t.Run("CanceledContextDoneBeforeCall", func(t *testing.T) {
		var vm ekuma.VM
		errStop := errors.New("stop")
		p, res := vm.NewPromise()
		canceled, cancel := context.WithCancelCause(ctx)
		cancel(errStop)
		if err := res.Reject(canceled, errors.New("boom")); !errors.Is(err, errStop) {
			t.Errorf("Reject: got %v, want %v", err, errStop)
		}
		if st, _ := p.PromiseState(); st != ekuma.PromisePending {
			t.Errorf("got %v, want pending", st)
		}
		checkUnusable(t, func() { res.Reject(ctx, errors.New("after")) })
	})

	t.Run("TypedNilErrorWithCanceledContext", func(t *testing.T) {
		var vm ekuma.VM
		p, res := vm.NewPromise()
		canceled, cancel := context.WithCancelCause(ctx)
		cancel(errors.New("stop"))
		for _, err := range []error{(*ekuma.ScriptError)(nil), sliceError(nil), funcError(nil)} {
			got := recoverHostPanic(func() {
				_ = res.Reject(canceled, err)
			})
			if got != "ekuma: PromiseResolver.Reject: nil error" {
				t.Errorf("Reject(%T) panic = %v, want nil error panic", err, got)
			}
		}
		if st, _ := p.PromiseState(); st != ekuma.PromisePending {
			t.Errorf("got %v, want pending", st)
		}
		if _, err := runScript(ctx, &vm, "ok.js", `1 + 1`); err != nil {
			t.Errorf("idle VM was poisoned: %v", err)
		}
	})
}

// TestPromiseResolverThenable checks that a thenable is adopted, and that the promise, once
// resolved with it, ignores later calls while it is still pending.
func TestPromiseResolverThenable(t *testing.T) {
	var vm ekuma.VM
	p, res := vm.NewPromise()
	run(t, &vm, `var settle; var thenable = { then(f) { settle = f; } };`)
	thenable, err := vm.Global().Get(t.Context(), "thenable")
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Resolve(t.Context(), thenable); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := res.Reject(t.Context(), "second"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if st, _ := p.PromiseState(); st != ekuma.PromisePending {
		t.Errorf("after the second call: got %v, want pending", st)
	}
	run(t, &vm, `settle(42)`)
	if st, v := p.PromiseState(); st != ekuma.PromiseFulfilled || v.Int() != 42 {
		t.Errorf("after the thenable settled: got %v %v, want fulfilled 42", st, v)
	}
}

// TestRealmNewPromise checks that the promise and the TypeError of resolving it with itself
// belong to the realm of the resolver.
func TestRealmNewPromise(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	p, res := r.NewPromise()
	if err := res.Resolve(t.Context(), p); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	st, reason := p.PromiseState()
	if st != ekuma.PromiseRejected {
		t.Fatalf("got %v, want rejected", st)
	}
	for _, c := range []struct {
		v    ekuma.Value
		name string
	}{
		{
			v:    p,
			name: "Promise",
		},
		{
			v:    reason,
			name: "TypeError",
		},
	} {
		ctor, err := r.Global().Get(t.Context(), c.name)
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := c.v.InstanceOf(t.Context(), ctor); err != nil || !ok {
			t.Errorf("%v instanceof %s of the realm: got %v, %v, want true", c.v, c.name, ok, err)
		}
	}
}

// TestPromiseResolverInterrupt checks the state of a promise after ctx stops the JavaScript
// that resolving it runs.
func TestPromiseResolverInterrupt(t *testing.T) {
	errStop := errors.New("stop")
	setUp := func(t *testing.T) (*ekuma.VM, context.Context, ekuma.Value, *ekuma.PromiseResolver) {
		vm := &ekuma.VM{}
		ctx, cancel := context.WithCancelCause(t.Context())
		t.Cleanup(func() {
			cancel(nil)
		})
		stop := vm.FuncOf("stop", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			cancel(errStop)
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "stop", stop); err != nil {
			t.Fatal(err)
		}
		p, res := vm.NewPromise()
		if err := vm.Global().Set(t.Context(), "p", p); err != nil {
			t.Fatal(err)
		}
		return vm, ctx, p, res
	}

	t.Run("then getter", func(t *testing.T) {
		vm, ctx, p, res := setUp(t)
		thenable, err := runScript(t.Context(), vm, "thenable", `({ get then() { stop(); for (;;); } })`)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Resolve(ctx, thenable); !errors.Is(err, errStop) {
			t.Errorf("Resolve: got %v, want %v", err, errStop)
		}
		checkUnusable(t, func() { res.Resolve(t.Context(), 1) })
		if st, _ := p.PromiseState(); st != ekuma.PromisePending {
			t.Errorf("got %v, want pending", st)
		}
	})

	t.Run("reaction", func(t *testing.T) {
		vm, ctx, p, res := setUp(t)
		run(t, vm, `var ran = false; p.then(() => { stop(); for (;;); }); p.then(() => { ran = true; });`)
		if err := res.Resolve(ctx, 1); !errors.Is(err, errStop) {
			t.Errorf("Resolve: got %v, want %v", err, errStop)
		}
		if st, v := p.PromiseState(); st != ekuma.PromiseFulfilled || v.Int() != 1 {
			t.Errorf("got %v %v, want fulfilled 1", st, v)
		}
	})

	t.Run("done before the call", func(t *testing.T) {
		_, _, p, res := setUp(t)
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(errStop)
		if err := res.Resolve(ctx, 1); !errors.Is(err, errStop) {
			t.Errorf("Resolve: got %v, want %v", err, errStop)
		}
		if st, _ := p.PromiseState(); st != ekuma.PromisePending {
			t.Errorf("got %v, want pending", st)
		}
		checkUnusable(t, func() { res.Resolve(t.Context(), 2) })
	})
}

func TestPromiseResolverUnhandledRejection(t *testing.T) {
	var vm ekuma.VM
	var got []string
	var promises []ekuma.Value
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		promises = append(promises, promise)
		got = append(got, reason.String())
	})

	// The rejection is reported before Reject returns.
	p, res := vm.NewPromise()
	if err := res.Reject(t.Context(), "a"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if !slices.Equal(got, []string{"a"}) || !promises[0].Equal(p) {
		t.Errorf("got %q for %v, want [a] for the promise", got, promises)
	}

	// A handler added by a job before the reports is in time.
	got = nil
	p, res = vm.NewPromise()
	if err := vm.Global().Set(t.Context(), "p", p); err != nil {
		t.Fatal(err)
	}
	reject := vm.FuncOf("reject", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return nil, res.Reject(ctx, args[0])
	})
	if err := vm.Global().Set(t.Context(), "reject", reject); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `(async () => { reject("b"); await 0; p.catch(() => {}); })();`)
	if got != nil {
		t.Errorf("got %q, want none", got)
	}
}

func TestPromiseJobCreatesSecondRealm(t *testing.T) {
	var vm ekuma.VM
	var entered bool
	newHandler := vm.FuncOf("newHandler", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		r := vm.NewRealm()
		return r.FuncOf("probe", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			entered = ekuma.IsEnteredRealm(r)
			return nil, nil
		}), nil
	})
	if err := vm.Global().Set(t.Context(), "newHandler", newHandler); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `Promise.resolve().then(() => { Promise.resolve().then(newHandler()); })`)
	if !entered {
		t.Error("the next job did not enter the realm created during the drain")
	}
}

func TestPromiseJobRestoresEnteredRealm(t *testing.T) {
	var vm ekuma.VM
	drainRealm := vm.NewRealm()
	enqueue, err := runScript(t.Context(), &vm, "enqueue", `() => Promise.resolve().then(() => { throw 42; })`)
	if err != nil {
		t.Fatal(err)
	}
	// The host reports the rejection after the job and before leaving drainRealm.
	var restored bool
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		restored = ekuma.IsEnteredRealm(drainRealm)
	})
	if err := ekuma.InvokeInRealm(t.Context(), drainRealm, enqueue); err != nil {
		t.Fatal(err)
	}
	if !restored {
		t.Error("expected the rejection report in the realm that drained the job")
	}
}

func TestUnhandledRejectionNestedInterruption(t *testing.T) {
	var vm ekuma.VM
	cause := errors.New("stop in rejection handler")
	canceled, cancel := context.WithCancelCause(t.Context())
	cancel(cause)

	var calls int
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		calls++
		if calls == 1 {
			if _, err := vm.Global().Call(canceled, "eval", "1"); !errors.Is(err, cause) {
				t.Errorf("Call returned %v", err)
			}
		}
	})
	s, err := vm.ParseScript(t.Context(), "test", `Promise.reject("a"); Promise.reject("b"); 42`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Evaluate(t.Context()); !errors.Is(err, cause) {
		t.Errorf("Evaluate: got %v, want %v", err, cause)
	}
	if calls != 1 {
		t.Errorf("callback calls: got %d, want 1", calls)
	}
}

func TestUnhandledRejectionChangesByReports(t *testing.T) {
	var vm ekuma.VM
	var got []string
	run(t, &vm, `Promise.reject("without a callback")`)
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		got = append(got, reason.String())
		switch reason.String() {
		case "a":
			run(t, &vm, `b.catch(() => {}); Promise.reject("d")`)
		case "e":
			vm.SetUnhandledRejection(nil)
		}
	})

	// The promise that the first report handles is skipped, and the one that it rejects is last.
	run(t, &vm, `var b; Promise.reject("a"); b = Promise.reject("b"); Promise.reject("c")`)
	if want := []string{"a", "c", "d"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// A report that removes the callback discards the rest.
	got = nil
	run(t, &vm, `Promise.reject("e"); Promise.reject("f")`)
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		got = append(got, reason.String())
	})
	run(t, &vm, `Promise.reject("g")`)
	if want := []string{"e", "g"}; !slices.Equal(got, want) {
		t.Errorf("after the removal: got %q, want %q", got, want)
	}
}

func TestUnhandledRejectionClearAndReinstall(t *testing.T) {
	t.Run("MidExecution", func(t *testing.T) {
		var vm ekuma.VM
		var got []string
		if err := vm.Global().Set(t.Context(), "swap", vm.FuncOf("swap", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			vm.SetUnhandledRejection(nil)
			vm.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
				got = append(got, reason.String())
			})
			return nil, nil
		})); err != nil {
			t.Fatal(err)
		}
		vm.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
			got = append(got, "old:"+reason.String())
		})
		run(t, &vm, `Promise.reject("before"); swap(); Promise.reject("after")`)
		if want := []string{"after"}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("InsideCallback", func(t *testing.T) {
		var vm ekuma.VM
		var got []string
		vm.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
			got = append(got, "h1:"+reason.String())
			vm.SetUnhandledRejection(nil)
			vm.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
				got = append(got, "h2:"+reason.String())
			})
			run(t, &vm, `Promise.reject("c")`)
		})
		run(t, &vm, `Promise.reject("a"); Promise.reject("b")`)
		if want := []string{"h1:a", "h2:c"}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestRunJobsExpireWaitersNotificationAndSetClock(t *testing.T) {
	t.Run("ConcurrentNotifyDuringExpireWaiters", func(t *testing.T) {
		var vm1, vm2 ekuma.VM
		ctx := t.Context()
		sab, err := runScript(ctx, &vm1, "sab.js", `new SharedArrayBuffer(4)`)
		if err != nil {
			t.Fatal(err)
		}
		if err := vm1.Global().Set(ctx, "sab", sab); err != nil {
			t.Fatal(err)
		}
		if err := vm2.Global().Set(ctx, "sab", sab.SharedDataBlock()); err != nil {
			t.Fatal(err)
		}

		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		var clockCalls int
		notifyCh := make(chan struct{})
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			<-notifyCh
			if _, err := runScript(ctx, &vm2, "notify.js", `Atomics.notify(new Int32Array(sab), 0, 1)`); err != nil {
				t.Errorf("vm2 notify: %v", err)
			}
		}()

		vm1.SetClock(func() time.Time {
			clockCalls++
			if clockCalls == 1 {
				// Registration of Atomics.waitAsync deadline.
				return base
			}
			if clockCalls == 2 {
				// Called by expireWaiters: let vm2 notify before expireWaiters calls unlist(w),
				// and return a time past the deadline so popExpired pops w.
				close(notifyCh)
				<-doneCh
				return base.Add(10 * time.Second)
			}
			return base.Add(10 * time.Second)
		})

		if _, err := runScript(ctx, &vm1, "wait.js", `
			var result = "pending";
			const r = Atomics.waitAsync(new Int32Array(sab), 0, 0, 1000);
			r.value.then(v => { result = v; });
		`); err != nil {
			t.Fatal(err)
		}
		got, err := vm1.Global().Get(ctx, "result")
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "ok" {
			t.Errorf("result = %q, want %q", got.String(), "ok")
		}
	})

}

func TestUnhandledRejectionDeferral(t *testing.T) {
	var vm ekuma.VM
	var got []string
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		got = append(got, reason.String())
	})
	ekuma.DeferUnhandledRejections(&vm)
	run(t, &vm, `Promise.reject("b"); Promise.reject("c")`)
	if got != nil {
		t.Errorf("while deferred: got %q, want none", got)
	}
	var ex *ekuma.ScriptError
	if err := ekuma.TakeUnhandledRejection(&vm); !errors.As(err, &ex) || ex.Value.String() != "b" {
		t.Errorf("TakeUnhandledRejection: got %v, want b", err)
	}

	// The deferral ended, and the other deferred rejections are not reported.
	run(t, &vm, `Promise.reject("d")`)
	if want := []string{"d"}; !slices.Equal(got, want) {
		t.Errorf("after the deferral: got %q, want %q", got, want)
	}
}

func TestUnhandledRejectionManyHandledOrder(t *testing.T) {
	var vm ekuma.VM
	var reported []int
	vm.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
		reported = append(reported, reason.Int())
	})
	run(t, &vm, `
		const ps = [];
		for (let i = 0; i < 5000; i++) {
			ps.push(Promise.reject(i));
		}
		// Handle almost all in FIFO order, leaving specific indices unhandled.
		const keep = new Set([0, 7, 100, 1234, 2500, 3333, 4999]);
		for (let i = 0; i < ps.length; i++) {
			if (!keep.has(i)) ps[i].catch(() => {});
		}
	`)
	want := []int{0, 7, 100, 1234, 2500, 3333, 4999}
	if !slices.Equal(reported, want) {
		t.Errorf("reported order = %v, want %v", reported, want)
	}

	// Deferred rejections when the earliest rejected promises are handled before TakeUnhandledRejection.
	reported = nil
	ekuma.DeferUnhandledRejections(&vm)
	run(t, &vm, `
		const p0 = Promise.reject("first");
		const p1 = Promise.reject("second");
		const p2 = Promise.reject("third");
		p0.catch(() => {});
	`)
	var ex *ekuma.ScriptError
	if err := ekuma.TakeUnhandledRejection(&vm); !errors.As(err, &ex) || ex.Value.String() != "second" {
		t.Errorf("TakeUnhandledRejection after handling head: got %v, want second", err)
	}
}

func BenchmarkPromiseRejectedThenHandledMany(b *testing.B) {
	var vm ekuma.VM
	vm.SetUnhandledRejection(func(_ context.Context, _, _ ekuma.Value) {})
	if _, err := runScript(b.Context(), &vm, "setup", `
		function run(n) {
			const ps = new Array(n);
			for (let i = 0; i < n; i++) ps[i] = Promise.reject(i);
			for (let i = 0; i < n; i++) ps[i].catch(() => {});
		}
	`); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", 4000)); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPromiseResolverReleasesPromiseAfterSettle(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	var resolver *ekuma.PromiseResolver
	var weakBuf weak.Pointer[byte]
	func() {
		var p ekuma.Value
		p, resolver = vm.NewPromise()
		buf := make([]byte, 2<<20)
		weakBuf = weak.Make(&buf[0])
		if err := resolver.Resolve(ctx, vm.NewArrayBuffer(buf)); err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		_ = p
	}()

	for range 20 {
		runtime.GC()
		if weakBuf.Value() == nil {
			break
		}
	}
	if weakBuf.Value() != nil {
		t.Error("settled ekuma.PromiseResolver still retains resolved Promise and its value")
	}

	// Subsequent Resolve/Reject calls remain no-ops while preserving validation contracts.
	if err := resolver.Resolve(ctx, 123); err != nil {
		t.Errorf("second Resolve: got %v, want nil", err)
	}
	if err := resolver.Reject(ctx, "err"); err != nil {
		t.Errorf("Reject after Resolve: got %v, want nil", err)
	}

	// Canceled context must still be reported after settlement.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := resolver.Resolve(canceled, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("Resolve with canceled ctx after settle: got %v, want context.Canceled", err)
	}

	// Foreign VM value must still panic after settlement.
	var other ekuma.VM
	foreign := other.ValueOf(map[string]any{"x": 1})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Resolve with foreign Value after settle did not panic")
			}
		}()
		_ = resolver.Resolve(ctx, foreign)
	}()
	runtime.KeepAlive(resolver)
}

func TestPromiseAnyCustomConstructorForeignResolve(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	v, err := runScript(ctx, &vm, "promise_any_custom.js", `
		let results = {};

		// Case 1: already-settled foreign intrinsic resolve paired with custom reject.
		{
			let foreignResolve;
			new Promise((res) => { foreignResolve = res; });
			foreignResolve("done");

			let rejectedReason = null;
			function C(executor) {
				executor(foreignResolve, (r) => { rejectedReason = r; });
			}
			C.resolve = (v) => Promise.resolve(v);

			Promise.any.call(C, [Promise.reject("e1"), Promise.reject("e2")]);
			results.case1 = () => rejectedReason instanceof AggregateError &&
				rejectedReason.errors.length === 2 &&
				rejectedReason.errors[0] === "e1" &&
				rejectedReason.errors[1] === "e2";
		}

		// Case 2: pending foreign intrinsic resolve settled mid-flight before elements reject.
		{
			let foreignResolve;
			new Promise((res) => { foreignResolve = res; });

			let rej1, rej2;
			const p1 = new Promise((_, rej) => { rej1 = rej; });
			const p2 = new Promise((_, rej) => { rej2 = rej; });

			let rejectedReason = null;
			function C(executor) {
				executor(foreignResolve, (r) => { rejectedReason = r; });
			}
			C.resolve = (v) => Promise.resolve(v);

			Promise.any.call(C, [p1, p2]);
			foreignResolve("unrelated");
			rej1("a");
			rej2("b");
			results.case2 = () => rejectedReason instanceof AggregateError &&
				rejectedReason.errors.length === 2 &&
				rejectedReason.errors[0] === "a" &&
				rejectedReason.errors[1] === "b";
		}

		results;
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	for _, name := range []string{"case1", "case2"} {
		fn, err := v.Get(ctx, name)
		if err != nil {
			t.Fatalf("Get(%q): %v", name, err)
		}
		ok, err := fn.Invoke(ctx)
		if err != nil {
			t.Fatalf("%s(): %v", name, err)
		}
		if !ok.Bool() {
			t.Errorf("%s: custom reject did not receive expected AggregateError", name)
		}
	}
}

func TestPromiseCombinatorSharedMultiplexerReleasesElements(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	var weakBuf weak.Pointer[byte]
	func() {
		buf := make([]byte, 64<<10)
		weakBuf = weak.Make(&buf[0])
		if err := vm.Global().Set(ctx, "bigBuf", vm.NewArrayBuffer(buf)); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(ctx, &vm, "mux.js", `
			let muxRes, muxRej;
			const muxP = new Promise((res, rej) => {
				muxRes = res;
				muxRej = rej;
			});
			muxP.catch(() => {});

			function Mux(executor) {
				executor(muxRes, muxRej);
				return muxP;
			}
			Mux.resolve = (v) => Promise.resolve(v);

			// Keep pending element promises alive via their resolvers so the element
			// callbacks remain reachable after muxP settles.
			globalThis.keepRes1 = null;
			globalThis.keepRes2 = null;
			const pending1 = new Promise((res) => { globalThis.keepRes1 = res; });
			const pending2 = new Promise((res) => { globalThis.keepRes2 = res; });

			Promise.all.call(Mux, [Promise.resolve(bigBuf), pending1]);
			Promise.all.call(Mux, [pending2]);
			bigBuf = null;

			// Wait one microtask turn so Promise.resolve(bigBuf) populates e.values[0],
			// then settle muxP to trigger both combinators' onSettle callbacks.
			Promise.resolve().then(() => { muxRej("boom"); });
		`); err != nil {
			t.Fatal(err)
		}
	}()

	for range 30 {
		runtime.GC()
		if weakBuf.Value() == nil {
			break
		}
	}
	if weakBuf.Value() != nil {
		t.Error("first combinator's element buffer was not released after shared multiplexer settled")
	}
	runtime.KeepAlive(&vm)
}

func TestConcurrentPromiseStateShortStrings(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	pEmpty, err := runScript(ctx, &vm, "p1.js", `Promise.resolve("")`)
	if err != nil {
		t.Fatal(err)
	}
	pASCII, err := runScript(ctx, &vm, "p2.js", `Promise.reject("a")`)
	if err != nil {
		t.Fatal(err)
	}

	checkConcurrent := func() {
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 200 {
					st1, v1 := pEmpty.PromiseState()
					if st1 != ekuma.PromiseFulfilled || v1.String() != "" {
						t.Errorf("pEmpty = (%v, %q), want (Fulfilled, %q)", st1, v1.String(), "")
					}
					st2, v2 := pASCII.PromiseState()
					if st2 != ekuma.PromiseRejected || v2.String() != "a" {
						t.Errorf("pASCII = (%v, %q), want (Rejected, %q)", st2, v2.String(), "a")
					}
				}
			})
		}
		wg.Wait()
	}

	checkConcurrent()

	var other ekuma.VM
	func() {
		defer func() { _ = recover() }()
		_ = other.Global().Set(ctx, "foreign", pEmpty)
	}()
	checkConcurrent()
}

func TestPromiseReleasesPayload(t *testing.T) {
	type testCase struct {
		name   string
		script string
	}
	cases := []testCase{
		{
			name:   "all",
			script: `Promise.all([pending, Promise.reject(payload)]).catch(() => {})`,
		},
		{
			name:   "allKeyed",
			script: `Promise.allKeyed({pending, failure: Promise.reject(payload)}).catch(() => {})`,
		},
		{
			name:   "any",
			script: `Promise.any([pending, payload])`,
		},
		{
			name:   "race",
			script: `Promise.race([pending, payload])`,
		},
		{
			name: "splitPair",
			script: `
				const first = Promise.withResolvers(), second = Promise.withResolvers();
				function C(executor) {
					executor(first.resolve, second.reject);
					return first.promise;
				}
				C.resolve = x => x;
				Promise.all.call(C, [{then(f) { f(payload); }}, pending]);
				first.resolve(1);`,
		},
		{
			name: "savedExecutor",
			script: `
				let saved;
				function C(executor) {
					saved = executor;
					const value = payload;
					executor(() => value, () => value);
				}
				Promise.withResolvers.call(C);`,
		},
		{
			name: "lateExecutor",
			script: `
				let saved;
				function C(executor) { saved = executor; }
				try { Promise.withResolvers.call(C); } catch {}
				((value) => saved(undefined, () => value))(payload);`,
		},
		{
			name: "earlySubclass",
			script: `
				class Early extends Promise {
					constructor(executor) { super((resolve, reject) => { resolve(1); executor(resolve, reject); }); }
					static resolve(v) { return Promise.resolve(v); }
				}
				Promise.allSettled.call(Early, [pending, payload])`,
		},
		{
			name: "reusedPair",
			script: `
				const pair = Promise.withResolvers();
				pair.resolve(1);
				function C(executor) {
					executor(pair.resolve, pair.reject);
					return pair.promise;
				}
				C.resolve = v => Promise.resolve(v);
				Promise.allKeyed.call(C, {pending, payload})`,
		},
		{
			name: "substitute",
			script: `
				const pair = Promise.withResolvers();
				function C(executor) {
					executor(pair.resolve, pair.reject);
					return {};
				}
				C.resolve = v => Promise.resolve(v);
				Promise.allSettledKeyed.call(C, {pending, payload})`,
		},
	}
	for _, name := range []string{"all", "allSettled", "allKeyed", "allSettledKeyed", "any"} {
		// Arrays also supply enumerable keys to the keyed combinators.
		cases = append(cases, testCase{
			name: "abrupt/" + name,
			script: fmt.Sprintf(`
				let saved;
				const any = %t;
				function C(executor) { executor(() => {}, () => {}); }
				C.resolve = x => x;
				Promise.%s.call(C, [
					{then(f, r) { (any ? r : f)(payload); }},
					{then(f, r) { saved = any ? r : f; }},
					{get then() { throw 1; }}
				]);`, name == "any", name),
		})
		cases = append(cases, testCase{
			name: "wrapped/" + name,
			script: fmt.Sprintf(`
				const any = %t;
				let settle;
				class C extends Promise {
					constructor(executor) {
						super((resolve, reject) => {
							settle = resolve;
							if (any) executor(x => resolve(x), reject);
							else executor(resolve, x => reject(x));
						});
					}
					static resolve(x) { return x; }
				}
				C.%s([{then(f, r) { (any ? r : f)(payload); }}, pending]);
				settle(1);`, name == "any", name),
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			buf := make([]byte, 64<<10)
			ref := weak.Make(&buf[0])
			if err := vm.Global().Set(t.Context(), "payload", vm.NewArrayBuffer(buf)); err != nil {
				t.Fatal(err)
			}
			run := func(src string) {
				t.Helper()
				if _, err := runScript(t.Context(), &vm, "combinator.js", src); err != nil {
					t.Fatal(err)
				}
			}
			run("const pending = new Promise(() => {});\n" + tc.script + ";\npayload = null")
			if tc.name == "substitute" {
				runtime.GC()
				if ref.Value() == nil {
					t.Error("pending combinator lost its collected element")
				}
				run("pair.resolve(1)")
			}
			for range 3 {
				runtime.GC()
			}
			if ref.Value() != nil {
				t.Error("promise machinery retained the payload")
			}
			runtime.KeepAlive(&vm)
		})
	}
}

func TestPromiseCombinatorReleasesContinuationData(t *testing.T) {
	var vm ekuma.VM
	run(t, &vm, "const never = new Promise(() => {})")
	data := new([1024]byte)
	ref := weak.Make(data)
	vm.WithContinuationData(data, func() {
		run(t, &vm, `
			for (let i = 0; i < 32; i++) {
				Promise.race([never, 1]);
				Promise.any([never, 1]);
				Promise.all([never, Promise.reject(1)]).catch(() => {});
				Promise.allKeyed({never, fail: Promise.reject(1)}).catch(() => {});
			}
		`)
	})
	runtime.GC()
	if ref.Value() != nil {
		t.Error("pending input retained continuation data after early settlement")
	}
	runtime.KeepAlive(&vm)
}
