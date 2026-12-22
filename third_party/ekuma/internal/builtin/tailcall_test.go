// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

func TestTailArrayLikeNoLargeAllocation(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	// Warm up script compilation/runtime before measuring allocations.
	evalTestScript(t, cx, "warmup.js", `
		function noop() {}
		function tailApply(arg) {
			"use strict";
			return noop.apply(null, arg);
		}
		function tailReflect(arg) {
			"use strict";
			return Reflect.apply(noop, null, arg);
		}
		tailApply({ length: 0 });
		tailReflect({ length: 0 });
	`)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v := evalTestScript(t, cx, "run.js", `
		function run(fn) {
			try {
				fn({ length: 1 << 24, get 0() { throw "boom"; } });
			} catch (e) {
				return e;
			}
			return "no throw";
		}
		run(tailApply) + "|" + run(tailReflect);
	`)
	runtime.ReadMemStats(&after)

	if got := v.String(); got != "boom|boom" {
		t.Fatalf("got %q, want %q", got, "boom|boom")
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
		t.Errorf("TotalAlloc delta = %d bytes, want <= %d (tailArrayLike must cap initial slice capacity)", delta, 16<<20)
	}
}

func TestTailCallFrameLifetime(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	evalTestScript(t, cx, "tail_frame_lifetime.js", `
		function assertEq(got, want, msg) {
			if (got !== want) {
				throw new Error(msg + ": got " + JSON.stringify(got) + ", want " + JSON.stringify(want));
			}
		}

		// 1. .stack and .caller during tail-call Function.prototype.apply argument getter.
		{
			let seenStack, seenCaller, seenDirectCaller;
			function noop(x) { return x; }
			function sloppyHelper() {
				seenStack = new Error().stack;
				seenCaller = sloppyHelper.caller;
				return 42;
			}
			function directGetter() {
				seenDirectCaller = directGetter.caller;
				return 99;
			}
			function strictTailApply() {
				"use strict";
				return noop.apply(null, {
					length: 1,
					get 0() { return sloppyHelper(); },
				});
			}
			function strictTailApplyDirect() {
				"use strict";
				return noop.apply(null, Object.defineProperty({ length: 1 }, 0, { get: directGetter }));
			}
			function sloppyOuter() {
				const a = strictTailApply();
				const b = strictTailApplyDirect();
				return a + b;
			}
			assertEq(sloppyOuter(), 141, "tail apply result");
			assertEq(seenStack.includes("strictTailApply"), false, "tail apply stack omits strictTailApply: " + seenStack);
			assertEq(seenStack.includes("sloppyOuter"), true, "tail apply stack includes sloppyOuter: " + seenStack);
			assertEq(seenDirectCaller === sloppyOuter, true, "directGetter.caller is sloppyOuter");
			// Because get 0() is strict and tail-calls sloppyHelper(), its frame is also popped,
			// so sloppyHelper.caller is sloppyOuter as well.
			assertEq(seenCaller === sloppyOuter, true, "sloppyHelper tail-called from strict getter sees sloppyOuter");
		}

		// 2. .stack and .caller when the argument getter is a sloppy ordinary function.
		{
			let seenGetterCaller, seenStack;
			function noop(x) { return x; }
			function makeArgObj() {
				return Object.defineProperty({ length: 1 }, 0, {
					get: function sloppyGetter() {
						seenGetterCaller = sloppyGetter.caller;
						seenStack = new Error().stack;
						return 7;
					},
				});
			}
			function strictTailApplyObj(obj) {
				"use strict";
				return noop.apply(null, obj);
			}
			function strictTailReflectObj(obj) {
				"use strict";
				return Reflect.apply(noop, null, obj);
			}
			function sloppyOuterApply() {
				return strictTailApplyObj(makeArgObj());
			}
			function sloppyOuterReflect() {
				return strictTailReflectObj(makeArgObj());
			}
			assertEq(sloppyOuterApply(), 7, "sloppy getter apply result");
			assertEq(seenGetterCaller === sloppyOuterApply, true, "apply getter.caller === sloppyOuterApply");
			assertEq(seenStack.includes("strictTailApplyObj"), false, "apply getter stack omits strictTailApplyObj");
			assertEq(seenStack.includes("sloppyOuterApply"), true, "apply getter stack includes sloppyOuterApply");

			seenGetterCaller = null;
			seenStack = "";
			assertEq(sloppyOuterReflect(), 7, "sloppy getter Reflect.apply result");
			assertEq(seenGetterCaller === sloppyOuterReflect, true, "Reflect.apply getter.caller === sloppyOuterReflect");
			assertEq(seenStack.includes("strictTailReflectObj"), false, "Reflect.apply getter stack omits strictTailReflectObj");
			assertEq(seenStack.includes("sloppyOuterReflect"), true, "Reflect.apply getter stack includes sloppyOuterReflect");
		}

		// 3. .stack and .caller during tail-call Proxy get trap lookup.
		{
			let seenTrapStack, seenTrapCaller;
			function getTrap(t, prop) {
				if (prop === "apply") {
					seenTrapStack = new Error().stack;
					seenTrapCaller = getTrap.caller;
				}
				return undefined;
			}
			const handler = new Proxy({}, { get: getTrap });
			const p = new Proxy(function(x) { return x + 1; }, handler);
			function strictTailProxy() {
				"use strict";
				return p(10);
			}
			function sloppyOuterProxy() {
				return strictTailProxy();
			}
			assertEq(sloppyOuterProxy(), 11, "tail proxy result");
			assertEq(seenTrapStack.includes("strictTailProxy"), false, "proxy get trap stack omits strictTailProxy: " + seenTrapStack);
			assertEq(seenTrapStack.includes("sloppyOuterProxy"), true, "proxy get trap stack includes sloppyOuterProxy: " + seenTrapStack);
			assertEq(seenTrapCaller === sloppyOuterProxy, true, "proxy get trap caller === sloppyOuterProxy");
		}

		// 4. Tail-recursing through a Proxy whose get trap runs JS inspecting "apply"
		// reuses the frame (constant stack depth and > maxFrames iterations).
		{
			let depthAtStart = -1;
			let depthAtMid = -1;
			let step = 0;
			const handler = new Proxy({}, {
				get(t, prop) {
					if (prop === "apply") {
						step++;
						if (step === 2) {
							depthAtStart = new Error().stack.split("\n").length;
						} else if (step === 50) {
							depthAtMid = new Error().stack.split("\n").length;
						}
						return function(target, thisArg, args) {
							"use strict";
							return args[0] <= 0 ? "OK" : pRec(args[0] - 1);
						};
					}
					return undefined;
				},
			});
			const pRec = new Proxy(function() {}, handler);
			assertEq(pRec(12000), "OK", "deep tail recursion through Proxy with get trap");
			assertEq(depthAtMid, depthAtStart, "proxy get trap stack depth stayed constant");
		}

		// 5. Upvalue closing is preserved when tail-calling through apply/Proxy.
		{
			function strictWithUpval(x) {
				"use strict";
				let captured = x * 2;
				function readCaptured(add) { return captured + add; }
				return readCaptured.apply(null, { length: 1, get 0() { return 5; } });
			}
			assertEq(strictWithUpval(20), 45, "upvalue preserved across tail apply");
		}

		// 6. Tail-calling a non-callable value still includes the tail caller in the stack trace
		// (EvaluateCall step 6 throws before PrepareForTailCall).
		{
			function strictBadCallee(x) {
				"use strict";
				return x();
			}
			let stack = "";
			try {
				strictBadCallee(123);
			} catch (e) {
				stack = e.stack;
			}
			assertEq(stack.includes("strictBadCallee"), true, "non-callable tail call keeps strictBadCallee: " + stack);
		}

		// 7. Tail-calling a native function omits the strict tail-calling frame and works both
		// nested and when constructing with new.
		{
			function strictTailError() {
				"use strict";
				return Error("native-tail");
			}
			function outerNative() {
				return strictTailError();
			}
			const err = outerNative();
			assertEq(err.stack.includes("strictTailError"), false, "native tail call omits strictTailError: " + err.stack);
			assertEq(err.stack.includes("outerNative"), true, "native tail call includes outerNative: " + err.stack);

			function StrictCtor() {
				"use strict";
				this.ok = true;
				return Math.max(1, 2);
			}
			assertEq(new StrictCtor().ok, true, "new StrictCtor() preserves constructed this");
		}
	`)

	// Also exercise n == stop (top-level host Call) returning and throwing from a tail call to a native function.
	fnVal := evalTestScript(t, cx, "top_native.js", `
		(function topTailNative(mode) {
			"use strict";
			if (mode === "ok") {
				return Math.max(3, 9);
			}
			if (mode === "err") {
				return Error("top");
			}
			return Function.prototype.apply.call(123, null, []);
		})
	`)
	res, err := cx.HostCall(fnVal, value.Undefined, []value.Value{cx.StringFromGo("ok")})
	if err != nil {
		t.Fatalf("topTailNative(ok): %v", err)
	}
	if !res.IsNumber() || res.Number() != 9 {
		t.Errorf("topTailNative(ok) = %v, want 9", res)
	}
	errVal, err := cx.HostCall(fnVal, value.Undefined, []value.Value{cx.StringFromGo("err")})
	if err != nil {
		t.Fatalf("topTailNative(err): %v", err)
	}
	stackVal, err := cx.HostGet(errVal, cx.StringFromGo("stack"))
	if err != nil {
		t.Fatalf("get stack: %v", err)
	}
	if strings.Contains(string(stackVal.String()), "topTailNative") {
		t.Errorf("topTailNative(err).stack contains topTailNative:\n%s", stackVal.String())
	}
	if _, err := cx.HostCall(fnVal, value.Undefined, []value.Value{cx.StringFromGo("throw")}); err == nil {
		t.Errorf("topTailNative(throw) did not return an error")
	}
}

func TestCrossRealmTailCall(t *testing.T) {
	cxA, _ := engine.NewExecutionContext(nil)
	builtin.Install(cxA)
	cxB := cxA.CreateRealm(builtin.Install)
	cxC := cxA.CreateRealm(builtin.Install)

	if err := cxA.HostSet(value.ObjectValue(cxA.Global()), cxA.StringFromGo("realmB"), value.ObjectValue(cxB.Global())); err != nil {
		t.Fatalf("set realmB: %v", err)
	}
	if err := cxA.HostSet(value.ObjectValue(cxA.Global()), cxA.StringFromGo("realmC"), value.ObjectValue(cxC.Global())); err != nil {
		t.Fatalf("set realmC: %v", err)
	}

	evalTestScript(t, cxA, "cross_realm_tail.js", `
		function assertEq(got, want, msg) {
			if (got !== want) {
				throw new Error(msg + ": got " + String(got) + ", want " + String(want));
			}
		}

		// 1. Strict tail call from realm B into a Proxy: PrepareForTailCall keeps realm B
		// active until Call pushes a new context, so the apply trap's argArray is created in realm B.
		{
			const tailCallProxy = realmB.eval('(function tailCallProxy(p) { "use strict"; return p(1, 2); })');
			let seenArgs;
			const p = new realmB.Proxy(function() {}, {
				apply(target, thisArg, argArray) {
					seenArgs = argArray;
					return argArray.length;
				},
			});
			assertEq(tailCallProxy(p), 2, "proxy tail call return");
			assertEq(Object.getPrototypeOf(seenArgs), realmB.Array.prototype, "proxy argArray uses tail-caller realm B Array.prototype");
			assertEq(seenArgs instanceof realmB.Array, true, "proxy argArray is an instance of realmB.Array");
			assertEq(seenArgs instanceof Array, false, "proxy argArray does not use outer caller realm A Array");
		}

		// 2. Strict tail call from realm B into a revoked Proxy: TypeError comes from realm B.
		{
			const tailCallProxy = realmB.eval('(function tailCallProxy(p) { "use strict"; return p(); })');
			const rev = realmB.Proxy.revocable(function() {}, {});
			rev.revoke();
			let caught;
			try {
				tailCallProxy(rev.proxy);
			} catch (e) {
				caught = e;
			}
			assertEq(caught instanceof realmB.TypeError, true, "revoked proxy throws tail-caller realm B TypeError");
			assertEq(caught instanceof TypeError, false, "revoked proxy does not throw outer caller realm A TypeError");
		}

		// 2b. Strict tail call from realm B through realm C's Function.prototype.call:
		// the built-in pushes realm C, so Proxy argArray, revoked Proxy TypeError, and
		// non-callable TypeError all use realm C.
		{
			const tailCallVia = realmB.eval('(function tailCallVia(callFn, target) { "use strict"; return callFn.call(target, null, 1, 2); })');
			const callC = realmC.Function.prototype.call;

			let seenArgs;
			const p = new realmB.Proxy(function() {}, {
				apply(target, thisArg, argArray) {
					seenArgs = argArray;
					return argArray.length;
				},
			});
			assertEq(tailCallVia(callC, p), 2, "realmC call.call(proxy) return");
			assertEq(Object.getPrototypeOf(seenArgs), realmC.Array.prototype, "realmC call.call(proxy) argArray uses realmC.Array.prototype");
			assertEq(seenArgs instanceof realmC.Array, true, "realmC call.call(proxy) argArray is realmC.Array");
			assertEq(seenArgs instanceof realmB.Array, false, "realmC call.call(proxy) argArray is not realmB.Array");

			const rev = realmB.Proxy.revocable(function() {}, {});
			rev.revoke();
			let caughtRevoked;
			try {
				tailCallVia(callC, rev.proxy);
			} catch (e) {
				caughtRevoked = e;
			}
			assertEq(caughtRevoked instanceof realmC.TypeError, true, "realmC call.call(revokedProxy) throws realmC.TypeError");
			assertEq(caughtRevoked instanceof realmB.TypeError, false, "realmC call.call(revokedProxy) does not throw realmB.TypeError");
			assertEq(caughtRevoked instanceof TypeError, false, "realmC call.call(revokedProxy) does not throw realmA.TypeError");

			let caughtNonCallable;
			try {
				tailCallVia(callC, 123);
			} catch (e) {
				caughtNonCallable = e;
			}
			assertEq(caughtNonCallable instanceof realmC.TypeError, true, "realmC call.call(123) throws realmC.TypeError");
			assertEq(caughtNonCallable instanceof realmB.TypeError, false, "realmC call.call(123) does not throw realmB.TypeError");
			assertEq(caughtNonCallable instanceof TypeError, false, "realmC call.call(123) does not throw realmA.TypeError");
		}

		// 3. Cross-realm Function.prototype.call / apply / Reflect.apply wrapping a non-inlineable
		// target (generator) at the call-stack limit: RangeError comes from the wrapper's realm B.
		{
			function* gen() {}
			const callB = realmB.Function.prototype.call;
			const applyB = realmB.Function.prototype.apply;
			const reflectApplyB = realmB.Reflect.apply;

			function tailCallWrapper() {
				"use strict";
				return callB.call(gen, null);
			}
			function tailApplyWrapper() {
				"use strict";
				return applyB.call(gen, null, []);
			}
			function tailReflectApplyWrapper() {
				"use strict";
				return reflectApplyB(gen, null, []);
			}

			for (const [name, fn] of [
				["Function.prototype.call", tailCallWrapper],
				["Function.prototype.apply", tailApplyWrapper],
				["Reflect.apply", tailReflectApplyWrapper],
			]) {
				let caught;
				let ran = false;
				function reachLimit() {
					try {
						[0].forEach(reachLimit);
					} catch (e) {
						if (!ran) {
							ran = true;
							try {
								fn();
							} catch (err) {
								caught = err;
							}
						}
					}
				}
				reachLimit();
				assertEq(caught instanceof realmB.RangeError, true, name + " throws wrapper realm RangeError");
				assertEq(caught instanceof RangeError, false, name + " does not throw caller realm RangeError");
			}
		}
	`)

	// Also verify n == stop (direct host call from realm A into realm B's strict tail-caller).
	tailFromB := evalTestScript(t, cxB, "tail_from_b.js", `
		(function tailFromB(p) { "use strict"; return p(10, 20); })
	`)
	proxyFromB := evalTestScript(t, cxA, "proxy_for_top.js", `
		globalThis.topSeenArgs = null;
		new realmB.Proxy(function() {}, {
			apply(target, thisArg, argArray) {
				globalThis.topSeenArgs = argArray;
				return argArray.length;
			},
		});
	`)
	res, err := cxA.HostCall(tailFromB, value.Undefined, []value.Value{proxyFromB})
	if err != nil {
		t.Fatalf("HostCall(tailFromB, proxy): %v", err)
	}
	if !res.IsNumber() || res.Number() != 2 {
		t.Errorf("HostCall(tailFromB, proxy) = %v, want 2", res)
	}
	okVal := evalTestScript(t, cxA, "check_top_args.js", `
		Object.getPrototypeOf(globalThis.topSeenArgs) === realmB.Array.prototype && (globalThis.topSeenArgs instanceof realmB.Array) && !(globalThis.topSeenArgs instanceof Array)
	`)
	if !okVal.IsBool() || !value.ToBoolean(okVal) {
		t.Errorf("top-level host tail call into Proxy created argArray in wrong realm")
	}

	revokedProxy := evalTestScript(t, cxA, "revoked_for_top.js", `
		const r = realmB.Proxy.revocable(function() {}, {});
		r.revoke();
		r.proxy;
	`)
	_, err = cxA.HostCall(tailFromB, value.Undefined, []value.Value{revokedProxy})
	if err == nil {
		t.Errorf("HostCall(tailFromB, revokedProxy) did not return an error")
	}
}
