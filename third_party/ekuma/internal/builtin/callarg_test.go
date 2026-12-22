// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func evalTestScript(t *testing.T, cx *engine.ExecutionContext, name, src string) value.Value {
	t.Helper()
	s, err := cx.ParseScript(nil, name, wtf8.String(src))
	if err != nil {
		t.Fatalf("ParseScript(%s): %v", name, err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation(%s): %v", name, err)
	}
	return v
}

func TestMaxCallArgsFastPaths(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates 1<<24-element arrays")
	}
	cx, host := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	other := host.CreateRealm(builtin.Install)
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("other"), other.GlobalObject()); err != nil {
		t.Fatal(err)
	}

	// Build one packed dense array of length MaxCallArgs+1 and one of length MaxCallArgs
	// and reuse them across all subcases.
	evalTestScript(t, cx, "setup.js", fmt.Sprintf(`
		const LIMIT = %d;
		const big = new Array(LIMIT + 1).fill(0);
		const atLimit = new Array(LIMIT).fill(0);
		let called = 0;
		function target() { called++; return arguments.length; }
		class Base { constructor() { called++; } }
		class Sub extends Base {
			constructor(mode) {
				if (mode === "single") {
					super(...big);
				} else {
					super(1, ...big);
				}
			}
		}

		function assertTooMany(name, fn, expectedRangeError = RangeError) {
			let caught = null;
			try {
				fn();
			} catch (e) {
				caught = e;
			}
			if (!(caught instanceof expectedRangeError)) {
				throw new Error(name + ": expected RangeError, got " + caught);
			}
		}
	`, engine.MaxCallArgs))

	evalTestScript(t, cx, "cases.js", `
		assertTooMany("Function.prototype.apply", () => target.apply(null, big));
		assertTooMany("Reflect.apply", () => Reflect.apply(target, null, big));
		assertTooMany("Reflect.construct", () => Reflect.construct(Base, big));

		assertTooMany("tail Function.prototype.apply", () => {
			return (function() { "use strict"; return target.apply(null, big); })();
		});
		assertTooMany("cross-realm tail Function.prototype.apply", () => {
			return (function() { "use strict"; return other.Function.prototype.apply.call(target, null, big); })();
		}, other.RangeError);

		assertTooMany("tail Reflect.apply", () => {
			return (function() { "use strict"; return Reflect.apply(target, null, big); })();
		});
		assertTooMany("cross-realm tail Reflect.apply", () => {
			return (function() { "use strict"; return other.Reflect.apply(target, null, big); })();
		}, other.RangeError);

		assertTooMany("OpCallSpread single", () => target(...big));
		assertTooMany("OpCallSpread multi", () => target(1, ...big));
		assertTooMany("OpCallSpread push past limit", () => target(...atLimit, 1));
		assertTooMany("OpNewSpread single", () => new Base(...big));
		assertTooMany("OpNewSpread multi", () => new Base(1, ...big));
		assertTooMany("OpSuperSpread single", () => new Sub("single"));
		assertTooMany("OpSuperSpread multi", () => new Sub("multi"));
		assertTooMany("OpTailCallSpread single", () => {
			return (function() { "use strict"; return target(...big); })();
		});
		assertTooMany("OpTailCallSpread multi", () => {
			return (function() { "use strict"; return target(1, ...big); })();
		});
		assertTooMany("OpCallEvalSpread", () => eval(...big));
		assertTooMany("OpTailCallEvalSpread", () => {
			return (function() { "use strict"; return eval(...big); })();
		});
		assertTooMany("forward spread with custom arguments iterator", () => {
			function fwd() {
				arguments[Symbol.iterator] = function() {
					return big[Symbol.iterator]();
				};
				return target(...arguments);
			}
			return fwd();
		});

		// Incremental limit check on an infinite generator must throw on the first
		// element past LIMIT and close the iterator.
		let yielded = 0;
		let closed = false;
		function* inf() {
			try {
				while (true) {
					yielded++;
					yield 1;
				}
			} finally {
				closed = true;
			}
		}
		assertTooMany("incremental generator spread", () => target(...atLimit, ...inf()));
		if (yielded !== 1 || !closed) {
			throw new Error("generator state: yielded=" + yielded + " closed=" + closed);
		}

		const iteratorProto = Object.getPrototypeOf([][Symbol.iterator]());
		let closes = 0;
		iteratorProto.return = function() { closes++; return {}; };
		assertTooMany("single spread with return", () => target(...big));
		assertTooMany("multiple spreads with return", () => target(...atLimit, ...[1]));
		delete iteratorProto.return;
		if (closes !== 2) {
			throw new Error("array iterator closes = " + closes);
		}

		// Array literal spreads are not restricted by MaxCallArgs.
		const lit = [...big];
		if (lit.length !== LIMIT + 1) {
			throw new Error("array literal length = " + lit.length);
		}

		if (called !== 0) {
			throw new Error("target/constructor was called " + called + " times");
		}
	`)
}

func TestRegExpReplaceMaxCallArgs(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates 1<<24-element capture lists")
	}
	cx, host := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	other := host.CreateRealm(builtin.Install)
	if err := cx.HostSet(cx.GlobalObject(), cx.StringFromGo("other"), other.GlobalObject()); err != nil {
		t.Fatal(err)
	}

	evalTestScript(t, cx, "regexp_replace_max_args.js", fmt.Sprintf(`
		const LIMIT = %d;
		let called = 0;
		function replacer() {
			called++;
			return arguments.length;
		}

		function assertTooMany(name, fn, expectedRangeError = RangeError) {
			let caught = null;
			try {
				fn();
			} catch (e) {
				caught = e;
			}
			if (!(caught instanceof expectedRangeError)) {
				throw new Error(name + ": expected RangeError, got " + caught);
			}
		}

		// Captures exceed LIMIT (length = LIMIT + 1 -> captures = LIMIT, total args = LIMIT + 3).
		assertTooMany("RegExp[Symbol.replace] captures at LIMIT", () => {
			return RegExp.prototype[Symbol.replace].call(
				{ exec() { return { 0: "a", index: 0, length: LIMIT + 1 }; } },
				"a",
				replacer,
			);
		});

		// Boundary without groups: captures = LIMIT - 2 <= LIMIT, total args = LIMIT + 1.
		assertTooMany("RegExp[Symbol.replace] boundary without groups", () => {
			return RegExp.prototype[Symbol.replace].call(
				{ exec() { return { 0: "a", index: 0, length: LIMIT - 1 }; } },
				"a",
				replacer,
			);
		});

		// Boundary with groups: captures = LIMIT - 3 <= LIMIT, total args = LIMIT + 1.
		assertTooMany("RegExp[Symbol.replace] boundary with groups", () => {
			return RegExp.prototype[Symbol.replace].call(
				{ exec() { return { 0: "a", index: 0, length: LIMIT - 2, groups: {} }; } },
				"a",
				replacer,
			);
		});

		// Cross-realm error must come from the RegExp.prototype[Symbol.replace] realm.
		assertTooMany("cross-realm RegExp[Symbol.replace]", () => {
			return other.RegExp.prototype[Symbol.replace].call(
				{ exec() { return { 0: "a", index: 0, length: LIMIT - 1 }; } },
				"a",
				replacer,
			);
		}, other.RangeError);

		// ECMA-262 §22.2.6.11: Get(result, "groups") runs before calling replaceValue,
		// so a throwing "groups" getter must throw before the MaxCallArgs check fires.
		let groupsErr = null;
		try {
			RegExp.prototype[Symbol.replace].call(
				{
					exec() {
						return {
							0: "a",
							index: 0,
							length: LIMIT - 1,
							get groups() {
								throw new TypeError("groups boom");
							},
						};
					},
				},
				"a",
				replacer,
			);
		} catch (e) {
			groupsErr = e;
		}
		if (!(groupsErr instanceof TypeError) || groupsErr.message !== "groups boom") {
			throw new Error("expected TypeError('groups boom'), got " + groupsErr);
		}

		if (called !== 0) {
			throw new Error("replacer was called " + called + " times");
		}
	`, engine.MaxCallArgs))
}

func TestHostCallAndConstructMaxCallArgs(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	evalTestScript(t, cx, "host_setup.js", `
		var called = 0;
		function target() { called++; return arguments.length; }
		var boundTarget = target.bind(null);
		var Base = class { constructor() { called++; } };
		var boundBase = Base.bind(null);
	`)

	tooMany := make([]value.Value, engine.MaxCallArgs+1)

	getGlobal := func(name string) value.Value {
		t.Helper()
		v, err := cx.HostGet(cx.GlobalObject(), cx.StringFromGo(name))
		if err != nil {
			t.Fatalf("HostGet(%s): %v", name, err)
		}
		return v
	}

	assertTooManyErr := func(name string, err error) {
		t.Helper()
		ex, ok := errors.AsType[*value.Error](err)
		if !ok || !ex.Value.IsObject() || cx.ProtoOf(ex.Value.Object()) != cx.Intrinsic(value.IntrinsicRangeErrorPrototype) {
			t.Fatalf("%s: expected RangeError, got %v", name, err)
		}
	}

	for _, name := range []string{"target", "boundTarget", "Array"} {
		_, err := cx.HostCall(getGlobal(name), value.Undefined, tooMany)
		assertTooManyErr("HostCall "+name, err)
	}
	for _, name := range []string{"Base", "boundBase", "Array"} {
		_, err := cx.HostConstruct(getGlobal(name), tooMany)
		assertTooManyErr("HostConstruct "+name, err)
	}

	called := getGlobal("called")
	if !called.IsNumber() || called.Number() != 0 {
		t.Fatalf("expected called == 0, got %v", called)
	}
}
