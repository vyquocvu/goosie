// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestInterruptWithoutCause(t *testing.T) {
	cx := newTestContext(t)
	cx.Interrupt(nil)
	_, err := runScript(cx, "interrupted", `while (true) {}`)
	interrupted, ok := errors.AsType[*engine.InterruptedError](err)
	if !ok {
		t.Fatalf("got %v, want *engine.InterruptedError", err)
	}
	if interrupted.Cause != nil {
		t.Errorf("got cause %v, want nil", interrupted.Cause)
	}
}

func TestInterruptBetweenNumericStepAndLoopBackedge(t *testing.T) {
	for _, condition := range []string{"++i < 3", "++i < limit", "i-- > 0"} {
		t.Run(condition, func(t *testing.T) {
			cx := newTestContext(t)
			cause := errors.New("stop")
			stop := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				cx.Interrupt(cause)
				return heap.Undefined
			})
			if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stop); err != nil {
				t.Fatal(err)
			}
			visitsKey := cx.Intern("visits")
			src := `var visits = 0;
				(function (limit) {
					let i = 1;
					do {
						visits++;
						if (i === 1) stop();
					} while (` + condition + `);
				})(3);`
			if _, err := runScript(cx, "loop", src); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			v, ok := heap.DiagnosticDataProperty(cx.GlobalObject().Object(), visitsKey)
			if !ok || !v.IsNumber() || v.Number() != 1 {
				t.Errorf("visits = %v (ok=%v), want 1", v, ok)
			}
		})
	}
}

func TestInterruptOnLongFunctionReturn(t *testing.T) {
	cx := newTestContext(t)
	cause := errors.New("stop")
	stop := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		cx.Interrupt(cause)
		return heap.Undefined
	})
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stop); err != nil {
		t.Fatal(err)
	}
	returnedKey := cx.Intern("returned")
	src := `var returned = 0;
		function f(n) {
			var x = 0;
			if (n === 0) {
				stop();
			} else {
				f(n - 1);
			}
			` + strings.Repeat("x++;", heap.PollReturnCodeLen) + `
			returned++;
		}
		f(3);`
	if _, err := runScript(cx, "return", src); !errors.Is(err, cause) {
		t.Errorf("got %v, want %v", err, cause)
	}
	v, ok := heap.DiagnosticDataProperty(cx.GlobalObject().Object(), returnedKey)
	if !ok || !v.IsNumber() || v.Number() != 1 {
		t.Errorf("returned = %v (ok=%v), want 1", v, ok)
	}
}

func TestInterruptOnExceptionUnwind(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{
			name: "finally",
			body: `function f(n) {
				try {
					if (n === 0) {
						stop();
						throw 1;
					}
					f(n - 1);
				} finally {
					handlers++;
				}
			}`,
		},
		{
			name: "catch",
			body: `function f(n) {
				try {
					if (n === 0) {
						stop();
						throw 1;
					}
					f(n - 1);
				} catch (e) {
					handlers++;
					throw e;
				}
			}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			cause := errors.New("stop")
			stop := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				cx.Interrupt(cause)
				return heap.Undefined
			})
			if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stop); err != nil {
				t.Fatal(err)
			}
			handlersKey := cx.Intern("handlers")
			src := `var handlers = 0;` + tc.body + `try { f(3); } catch (e) {}`
			if _, err := runScript(cx, tc.name, src); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			v, ok := heap.DiagnosticDataProperty(cx.GlobalObject().Object(), handlersKey)
			if !ok || !v.IsNumber() || v.Number() != 0 {
				t.Errorf("handlers = %v (ok=%v), want 0", v, ok)
			}
		})
	}
}

func TestLongDerivedConstructorDepth(t *testing.T) {
	cx := newTestContext(t)
	src := `class B {}
		class C extends B {
			constructor(n) {
				var x = 0;
				` + strings.Repeat("x++;", heap.PollReturnCodeLen) + `
				if (n > 0) new C(n - 1);
				super();
			}
		}
		new C(600);
		1;`
	v, err := runScript(cx, "derived-depth", src)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if !v.IsNumber() || v.Number() != 1 {
		t.Errorf("got %v, want 1", v)
	}
}

func TestLocaleComparePollsWithoutIntl(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "setup", `
		if (typeof Intl !== "undefined") throw new Error("expected default locale comparison");
		const a = "a".repeat(1 << 20), b = a + "b";
		a.length + b.length;
	`); err != nil {
		t.Fatal(err)
	}
	heap.PollerStartPollWatchdog(engine.PollerOf(cx), 0, nil)
	v, err := runScript(cx, "compare", `a.localeCompare(b)`)
	polls, _ := heap.PollerStopPollWatchdog(engine.PollerOf(cx))
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsNumber() || v.Number() >= 0 {
		t.Error("expected a to sort before b")
	}
	if polls < 10 {
		t.Errorf("polls = %d, want >= 10", polls)
	}
}

// TestSearchPollsForLongPattern checks that preparing the search for a long pattern that could
// match inside a surrogate pair polls.
func TestSearchPollsForLongPattern(t *testing.T) {
	cx := newTestContext(t)
	const parts = 4
	// The text is too short for reading it to poll.
	text := cx.NewString("é" + wtf8.String(strings.Repeat("x", 100)))
	// The pattern starts with a lone low surrogate.
	sub := cx.NewString(wtf8.String("\xed\xb0\x80" + strings.Repeat("x", parts*poll.Interval)))
	var polls int
	if got := text.UnitIndexOf(poll.Func(func() { polls++ }), sub, 0); got != -1 {
		t.Errorf("UnitIndexOf = %d, want -1", got)
	}
	// Counting the code units must poll even when the pattern cannot fit.
	if want := 2 * parts; polls < want {
		t.Errorf("got %d polls, want at least %d", polls, want)
	}
}

// TestLongPassesPoll checks that a pass over many properties or elements of one object stops when
// an interruption is pending.
func TestLongPassesPoll(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		pass func(cx *engine.ExecutionContext, o *heap.Object)
	}{
		{
			name: "search for an enumerable property",
			src:  `for (i = 0; i < 1 << 16; i++) Object.defineProperty(o, "p" + i, { value: 0 });`,
			pass: func(cx *engine.ExecutionContext, o *heap.Object) {
				heap.ObjectShape(o).HasEnumerableString()
			},
		},
		{
			name: "search for an element",
			src:  `for (i = 0; i < 1 << 17; i++) o[i] = 0; for (i = 0; i < 1 << 16; i++) delete o[i];`,
			pass: func(cx *engine.ExecutionContext, o *heap.Object) {
				heap.ObjectHasElement(o)
			},
		},
		{
			name: "copy of elements",
			src:  `o.p = 0; for (i = 0; i <= 1 << 20; i++) o[i] = 0;`,
			pass: func(cx *engine.ExecutionContext, o *heap.Object) {
				heap.ObjectTakeDataProperties(cx.NewOrdinaryObject(), o)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			pass := cx.NewFunction("pass", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
				cx.Interrupt(nil)
				tc.pass(cx, args[0].Object())
				t.Error("the pass ended")
				return heap.Undefined
			})
			if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("pass"), pass); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(cx, "pass", `var i, o = {}; `+tc.src+` pass(o);`); err == nil {
				t.Error("the script was not interrupted")
			}
		})
	}
}

// TestArrayTruncationPolls checks that a store to the length of an array that removes many
// elements stops when an interruption is pending.
func TestArrayTruncationPolls(t *testing.T) {
	cx := newTestContext(t)
	cause := errors.New("stop")
	stop := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		cx.Interrupt(cause)
		return heap.Undefined
	})
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stop); err != nil {
		t.Fatal(err)
	}
	// The elements that remain keep the storage, so that the removed ones are cleared.
	doneKey := cx.Intern("done")
	const src = `var done = false, a = new Array(3 << 20).fill(0); stop(); a.length = 1 << 20; done = true;`
	if _, err := runScript(cx, "truncation", src); !errors.Is(err, cause) {
		t.Errorf("got %v, want %v", err, cause)
	}
	if done, ok := heap.DiagnosticDataProperty(cx.GlobalObject().Object(), doneKey); !ok || heap.ToBoolean(done) {
		t.Errorf("the truncation was not interrupted (done=%v, ok=%v)", done, ok)
	}
}

// TestFunctionRealmPollsOnDeepProxyChain checks that functionRealmOrNil polls for interruptions
// when walking deep Proxy and bound-function chains.
func TestFunctionRealmPollsOnDeepProxyChain(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(cx *engine.ExecutionContext, target *heap.Object) *heap.Object
	}{
		{
			name: "proxy chain",
			wrap: func(cx *engine.ExecutionContext, target *heap.Object) *heap.Object {
				handler := heap.ObjectValue(cx.NewOrdinaryObject())
				return cx.ProxyCreate(heap.ObjectValue(target), handler)
			},
		},
		{
			name: "mixed bound and proxy chain",
			wrap: func(cx *engine.ExecutionContext, target *heap.Object) *heap.Object {
				handler := heap.ObjectValue(cx.NewOrdinaryObject())
				b := cx.BoundFunctionCreate(target, heap.Undefined, nil)
				return cx.ProxyCreate(heap.ObjectValue(b), handler)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			cause := errors.New("stop")
			base := cx.NewFunction("base", func(*engine.ExecutionContext, heap.Value, []heap.Value) heap.Value {
				return heap.Undefined
			}).Object()
			cur := base
			cx.Run(func() {
				for range 2 * poll.Interval {
					cur = tc.wrap(cx, cur)
				}
			})
			probe := cx.NewFunction("probe", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				cx.Interrupt(cause)
				cx.FunctionRealm(cur)
				t.Error("FunctionRealm finished without noticing interruption")
				return heap.Undefined
			})
			if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("probe"), probe); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(cx, "probe", `probe();`); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
		})
	}
}

// TestIsConstructorDeepBoundChain checks that IsConstructor runs in O(1) without recursing
// through arbitrarily deep bound chains and preserves constructor status across proxy revocation.
func TestIsConstructorDeepBoundChain(t *testing.T) {
	cx := newTestContext(t)
	ctorVal, err := runScript(cx, "ctor", `(function C() {})`)
	if err != nil {
		t.Fatal(err)
	}
	arrowVal, err := runScript(cx, "arrow", `(() => {})`)
	if err != nil {
		t.Fatal(err)
	}
	const depth = 200_000
	ctor := ctorVal.Object()
	arrow := arrowVal.Object()
	var revokedProxy *heap.Object
	cx.Run(func() {
		for range depth {
			ctor = cx.BoundFunctionCreate(ctor, heap.Undefined, nil)
			arrow = cx.BoundFunctionCreate(arrow, heap.Undefined, nil)
		}
		revokedProxy = cx.ProxyCreate(heap.ObjectValue(ctor), heap.ObjectValue(cx.NewOrdinaryObject()))
		engine.RevokeProxy(revokedProxy)
	})
	if !cx.IsConstructor(ctor) {
		t.Errorf("IsConstructor(deep bound ctor) = false, want true")
	}
	if cx.IsConstructor(arrow) {
		t.Errorf("IsConstructor(deep bound arrow) = true, want false")
	}
	if !cx.IsConstructor(revokedProxy) {
		t.Errorf("IsConstructor(revoked proxy of ctor) = false, want true")
	}
}

// TestIsArrayPollsOnDeepProxyChain checks that Array.isArray / ExecutionContext.IsArray polls for
// interruptions when unwrapping deeply nested Proxy chains.
func TestIsArrayPollsOnDeepProxyChain(t *testing.T) {
	cx := newTestContext(t)
	cause := errors.New("stop")
	var cur *heap.Object
	cx.Run(func() {
		cur = cx.NewArray(nil)
		handler := heap.ObjectValue(cx.NewOrdinaryObject())
		for range 2 * poll.Interval {
			cur = cx.ProxyCreate(heap.ObjectValue(cur), handler)
		}
	})
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("deepProxy"), heap.ObjectValue(cur)); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(cx, "ok", `Array.isArray(deepProxy)`)
	if err != nil {
		t.Fatalf("Array.isArray(deepProxy) unexpected error: %v", err)
	}
	if !heap.ToBoolean(v) {
		t.Fatalf("Array.isArray(deepProxy) = %v, want true", v)
	}

	probe := cx.NewFunction("probe", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		cx.Interrupt(cause)
		cx.IsArray(heap.ObjectValue(cur))
		t.Error("IsArray finished without noticing interruption")
		return heap.Undefined
	})
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("probe"), probe); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(cx, "probe", `probe();`); !errors.Is(err, cause) {
		t.Errorf("got %v, want %v", err, cause)
	}
}

// TestPrototypeChainWalksPoll checks that property lookup, instanceof, InheritsHasInstance, and
// SetPrototypeOf poll for interruptions on very deep plain-object prototype chains.
func TestPrototypeChainWalksPoll(t *testing.T) {
	setup := func(t *testing.T) (cx *engine.ExecutionContext, leaf, other, fnWithDeepProto, ctor, missingKey *heap.Object) {
		t.Helper()
		cx = newTestContext(t)
		cx.Run(func() {
			cur := cx.NewInstance(nil)
			for range 2 * poll.Interval {
				cur = cx.NewInstance(cur)
			}
			leaf = cur
			other = cx.NewOrdinaryObject()
			missingKey = cx.Intern("missingProp")
			fnWithDeepProto = cx.NewFunction("fn", func(*engine.ExecutionContext, heap.Value, []heap.Value) heap.Value {
				return heap.Undefined
			}).Object()
			heap.SpaceSetProto(engine.SpaceOf(cx), fnWithDeepProto, leaf)
		})
		ctorVal, err := runScript(cx, "ctor", `(Function.prototype.call, function C() {})`)
		if err != nil {
			t.Fatal(err)
		}
		ctor = ctorVal.Object()
		return cx, leaf, other, fnWithDeepProto, ctor, missingKey
	}

	// DiagnosticDataProperty must remain bounded and must not panic with InterruptSignal.
	cx, leaf, _, _, _, missingKey := setup(t)
	cx.Interrupt(errors.New("diag-stop"))
	if _, ok := heap.DiagnosticDataProperty(leaf, missingKey); ok {
		t.Errorf("DiagnosticDataProperty(leaf, missingKey) = true, want false")
	}
	cx.ClearInterrupt()

	for _, tc := range []struct {
		name string
		walk func(cx *engine.ExecutionContext, leaf, other, fnWithDeepProto, ctor, missingKey *heap.Object)
	}{
		{
			name: "RealmPart.Lookup",
			walk: func(cx *engine.ExecutionContext, leaf, _, _, _, missingKey *heap.Object) {
				heap.RealmLookup(engine.RealmPartOf(cx), leaf, missingKey)
			},
		},
		{
			name: "ExecutionContext.Get",
			walk: func(cx *engine.ExecutionContext, leaf, _, _, _, missingKey *heap.Object) {
				cx.Get(leaf, heap.NamedKey(missingKey))
			},
		},
		{
			name: "OrdinaryHasInstance",
			walk: func(cx *engine.ExecutionContext, leaf, _, _, ctor, _ *heap.Object) {
				cx.OrdinaryHasInstance(heap.ObjectValue(ctor), heap.ObjectValue(leaf))
			},
		},
		{
			name: "RealmPart.InheritsHasInstance",
			walk: func(cx *engine.ExecutionContext, _, _, fnWithDeepProto, _, _ *heap.Object) {
				heap.RealmInheritsHasInstance(engine.RealmPartOf(cx), fnWithDeepProto)
			},
		},
		{
			name: "SetPrototypeOf",
			walk: func(cx *engine.ExecutionContext, leaf, other, _, _, _ *heap.Object) {
				cx.SetPrototypeOf(other, leaf)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, leaf, other, fnWithDeepProto, ctor, missingKey := setup(t)
			cause := errors.New("stop-" + tc.name)
			probe := cx.NewFunction("probe", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
				cx.Interrupt(cause)
				tc.walk(cx, leaf, other, fnWithDeepProto, ctor, missingKey)
				t.Errorf("%s finished without noticing interruption", tc.name)
				return heap.Undefined
			})
			if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("probe"), probe); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(cx, "probe", `probe();`); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
		})
	}
}

func TestExecutionContextInterruptAndDeferredDiscard(t *testing.T) {
	t.Run("InterruptPoisonsContext", func(t *testing.T) {
		cx := newTestContext(t)
		cause := errors.New("stop")
		stopFn := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
			cx.Interrupt(cause)
			return heap.Undefined
		})
		if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stopFn); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(cx, "loop", `stop(); for (;;) {}`); !errors.Is(err, cause) {
			t.Fatalf("got %v, want %v", err, cause)
		}
		if !cx.Unusable() {
			t.Error("Unusable() = false after interruption, want true")
		}
		var panicked any
		func() {
			defer func() {
				panicked = recover()
			}()
			_, _ = runScript(cx, "reuse", `1 + 1`)
		}()
		if panicked != "ekuma: VM is unusable" {
			t.Errorf("re-entry after interruption: panic = %v, want %q", panicked, "ekuma: VM is unusable")
		}
	})

	t.Run("DeferredDiscardFinalizesOnNormalExit", func(t *testing.T) {
		cx := newTestContext(t)
		live := newTestContext(t)
		notifier := newTestContext(t)
		block := heap.NewSharedDataBlock(4, -1)

		discardDuringCall := cx.NewFunction("discardDuringCall", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
			cx.Discard()
			return heap.Undefined
		})
		if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("discardDuringCall"), discardDuringCall); err != nil {
			t.Fatal(err)
		}
		b := cx.NewSharedArrayBufferObject(nil, block)
		ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
		if _, ok := cx.Wait(ta, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register a waiter")
		}
		lb := live.NewSharedArrayBufferObject(nil, block)
		lta := heap.ObjectExtState(live.NewTypedArrayObject(nil, element.Int32, lb, 0, 1)).(*heap.TypedArray)
		if _, ok := live.Wait(lta, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("live waitAsync did not register a waiter")
		}

		// Calling Discard inside a host callback marks cx unusable while Running() is true.
		// When the outermost entry exits, Discard() must be finalized so cx's waiters are
		// unlisted and subsequent entry panics.
		var callPanic any
		func() {
			defer func() {
				callPanic = recover()
			}()
			_, _ = cx.HostCall(discardDuringCall, heap.Undefined, nil)
		}()
		if callPanic != "ekuma: VM is unusable" {
			t.Errorf("HostCall after Discard: panic = %v, want %q", callPanic, "ekuma: VM is unusable")
		}
		nb := heap.ObjectExtState(notifier.NewSharedArrayBufferObject(nil, block)).(*heap.ArrayBuffer)
		if got := notifier.NotifyWaiters(nb, 0, 1); got != 1 {
			t.Errorf("NotifyWaiters = %d, want 1", got)
		}
		if ran, err := live.RunJobs(); !ran || err != nil {
			t.Errorf("live.RunJobs() = %v, %v, want true, nil", ran, err)
		}
		var panicked any
		func() {
			defer func() {
				panicked = recover()
			}()
			_, _ = runScript(cx, "reuse", `1`)
		}()
		if panicked != "ekuma: VM is unusable" {
			t.Errorf("re-entry after deferred Discard: panic = %v, want %q", panicked, "ekuma: VM is unusable")
		}
	})

	t.Run("DiscardWakesAwaitJobs", func(t *testing.T) {
		cx := newTestContext(t)
		block := heap.NewSharedDataBlock(4, -1)
		b := cx.NewSharedArrayBufferObject(nil, block)
		ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
		if _, ok := cx.Wait(ta, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register a waiter")
		}
		done := make(chan any, 1)
		go func() {
			defer func() {
				done <- recover()
			}()
			_, _ = cx.AwaitJobs()
		}()
		engine.WaitForSyncSuspend(cx)
		cx.Discard()
		select {
		case got := <-done:
			if got != "ekuma: VM is unusable" {
				t.Errorf("AwaitJobs after Discard: panic = %v, want %q", got, "ekuma: VM is unusable")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("AwaitJobs did not wake after Discard")
		}
	})
}

func TestRegExpBacktrackStackLimit(t *testing.T) {
	cx := newTestContext(t)
	heap.SpaceRegExpMatcher(engine.SpaceOf(cx)).MaxStack = 64
	v, err := runScript(cx, "overflow", `
		var caught = false;
		try {
			/^(a|b)*$/.exec("ab".repeat(50) + "c");
		} catch (e) {
			caught = e instanceof RangeError;
		}
		caught && /^(a|b)*$/.test("ab");
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if !heap.ToBoolean(v) {
		t.Errorf("got %v, want true", v)
	}
}

func TestRegExpBacktrackStackLimitKernels(t *testing.T) {
	cx := newTestContext(t)
	heap.SpaceRegExpMatcher(engine.SpaceOf(cx)).MaxStack = 64

	// SplitUnmodified must not attempt a match at pos == size for non-empty strings,
	// while still matching at pos == 0 for empty strings.
	v, err := runScript(cx, "split-before-end", `
		const ascii = "a".repeat(40);
		const splitAscii = ascii.split(/$(?<=(a|b){40})/);
		const nonAscii = "😀".repeat(20);
		const splitNonAscii = nonAscii.split(/$(?<=(😀|😁){20})/u);
		const splitEmpty = "".split(/(?:)/);
		splitAscii.length === 1 && splitAscii[0] === ascii &&
			splitNonAscii.length === 1 && splitNonAscii[0] === nonAscii &&
			splitEmpty.length === 0;
	`)
	if err != nil {
		t.Fatalf("split-before-end: %v", err)
	}
	if !heap.ToBoolean(v) {
		t.Errorf("split-before-end: got %v, want true", v)
	}

	// replaceRegExp and replaceRegExpSubst must keep lastIndex and legacy RegExp statics
	// consistent with the slow path when a backtrack limit RangeError is thrown.
	v, err = runScript(cx, "replace-overflow-state", `
		const tail = "ab".repeat(30);

		const r1 = /(a|b){40}/g;
		r1.lastIndex = 7;
		let c1 = false;
		try { tail.replace(r1, "X"); } catch (e) { c1 = e instanceof RangeError; }

		const r2 = /(a|b){40}/g;
		r2.lastIndex = 9;
		let c2 = false;
		try { tail.replace(r2, "[$1]"); } catch (e) { c2 = e instanceof RangeError; }

		const r3 = /x|((a|b){40})/g;
		r3.lastIndex = 99;
		let c3 = false;
		try { ("x" + tail).replace(r3, "Y"); } catch (e) { c3 = e instanceof RangeError; }
		const r3LastIndex = r3.lastIndex;
		const r3LastMatch = RegExp.lastMatch;

		const r4 = /(x)|((a|b){40})/g;
		r4.lastIndex = 99;
		let c4 = false;
		try { ("x" + tail).replace(r4, "[$1]"); } catch (e) { c4 = e instanceof RangeError; }
		const r4LastIndex = r4.lastIndex;
		const r4LastMatch = RegExp.lastMatch;
		const r4Cap1 = RegExp.$1;

		const r5 = /(?<=x)|((a|b){40})/g;
		let c5 = false;
		try { ("x" + tail).replace(r5, "Z"); } catch (e) { c5 = e instanceof RangeError; }
		const r5LastIndex = r5.lastIndex;
		const r5LastMatch = RegExp.lastMatch;

		const r6 = /x|((a|b){40})/g;
		let c6 = false;
		try { ("😀x" + tail).replace(r6, "W"); } catch (e) { c6 = e instanceof RangeError; }
		const r6LastIndex = r6.lastIndex;
		const r6LastMatch = RegExp.lastMatch;

		c1 && r1.lastIndex === 0 &&
			c2 && r2.lastIndex === 0 &&
			c3 && r3LastIndex === 1 && r3LastMatch === "x" &&
			c4 && r4LastIndex === 1 && r4LastMatch === "x" && r4Cap1 === "x" &&
			c5 && r5LastIndex === 2 && r5LastMatch === "" &&
			c6 && r6LastIndex === 3 && r6LastMatch === "x";
	`)
	if err != nil {
		t.Fatalf("replace-overflow-state: %v", err)
	}
	if !heap.ToBoolean(v) {
		t.Errorf("replace-overflow-state: got %v, want true", v)
	}

	// StringMatchKernel must update lastIndex after each global match using UTF-16 code-unit
	// indices, including AdvanceStringIndex on empty matches across surrogate pairs.
	v, err = runScript(cx, "match-overflow-state", `
		(() => {
			const tail = "ab".repeat(30);

			const m1 = /x|((a|b){40})/g;
			m1.lastIndex = 50;
			let c1 = false;
			try { ("x" + tail).match(m1); } catch (e) { c1 = e instanceof RangeError; }
			const m1LastIndex = m1.lastIndex;
			const m1LastMatch = RegExp.lastMatch;

			const m2 = /x|((a|b){40})/g;
			let c2 = false;
			try { ("😀x" + tail).match(m2); } catch (e) { c2 = e instanceof RangeError; }
			const m2LastIndex = m2.lastIndex;
			const m2LastMatch = RegExp.lastMatch;

			const m3 = /(?=😀)|((a|b){40})/gu;
			let c3 = false;
			try { ("😀" + tail).match(m3); } catch (e) { c3 = e instanceof RangeError; }
			const m3LastIndex = m3.lastIndex;

			return c1 && m1LastIndex === 1 && m1LastMatch === "x" &&
				c2 && m2LastIndex === 3 && m2LastMatch === "x" &&
				c3 && m3LastIndex === 2;
		})();
	`)
	if err != nil {
		t.Fatalf("match-overflow-state: %v", err)
	}
	if !heap.ToBoolean(v) {
		t.Errorf("match-overflow-state: got %v, want true", v)
	}
}

func TestAsyncGeneratorDrainQueueNoRecursion(t *testing.T) {
	t.Run("interrupt", func(t *testing.T) {
		cx := newTestContext(t)
		cause := errors.New("stop")
		stop := cx.NewFunction("stop", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
			cx.Interrupt(cause)
			return heap.Undefined
		})
		if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("stop"), stop); err != nil {
			t.Fatal(err)
		}
		countKey := cx.Intern("count")
		src := `
			async function* ag() {}
			const g = ag();
			const p = Promise.resolve();
			var count = 0;
			Object.defineProperty(p, "constructor", {
				get() {
					if (++count === 5000) {
						stop();
					}
					g.return(p);
					throw 0;
				},
			});
			g.return(p);
		`
		if _, err := runScript(cx, "drain-interrupt", src); !errors.Is(err, cause) {
			t.Errorf("got %v, want %v", err, cause)
		}
		v, ok := heap.DiagnosticDataProperty(cx.GlobalObject().Object(), countKey)
		if !ok || !v.IsNumber() || v.Number() != 5000 {
			t.Errorf("count = %v (ok=%v), want 5000", v, ok)
		}
	})

	t.Run("bounded", func(t *testing.T) {
		cx := newTestContext(t)
		src := `
			async function* ag() {}
			const g = ag();
			const p = Promise.resolve();
			var count = 0;
			Object.defineProperty(p, "constructor", {
				get() {
					if (++count < 5000) {
						g.return(p);
					}
					throw 0;
				},
			});
			g.return(p).catch(() => {});
			var done = false;
			g.next().then(r => { done = r.done === true && r.value === undefined; });
		`
		if _, err := runScript(cx, "drain-bounded", src); err != nil {
			t.Fatalf("drain-bounded: %v", err)
		}
		v, err := runScript(cx, "check", "count === 5000 && done")
		if err != nil {
			t.Fatal(err)
		}
		if !heap.ToBoolean(v) {
			t.Errorf("got %v, want true", v)
		}
	})
}

func TestInterruptCacheSweep(t *testing.T) {
	cx := newTestContext(t)
	cause := errors.New("stop during cache sweep")
	if err := engine.InterruptCacheSweep(cx, cause); !errors.Is(err, cause) {
		t.Errorf("cache sweep returned %v, want interruption with %v", err, cause)
	}
	if cx.Running() {
		t.Error("agent still running after the interrupted sweep")
	}
}
