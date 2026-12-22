// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Eval in a parameter default checks for existing arguments bindings"
flags: [noStrict]
---*/

const errName = (fn) => {
	try {
		fn();
		return "ok";
	} catch (e) {
		return e.name;
	}
};
const a = errName(() => (function f(x = eval("var arguments = 42")) { return arguments; })());
const b = errName(() => (function f(x = eval("function arguments() { return 7; }")) { return arguments(); })());
const c = errName(() => (function f(x = eval("var arguments = 42")) { var arguments; return arguments; })());
const d = errName(() => (function f(arguments = eval("var arguments = 42")) { return arguments; })());
const e = errName(() => (function f({ arguments } = eval("var arguments = 42")) { return arguments; })());
const f = (function outer() {
	const arrow = (x = eval("var arguments = 42")) => arguments;
	return arrow();
})();
const g = (function f({ arguments } = { arguments: 7 }) { return arguments; })();
const h = (function f(x = eval("{ function arguments() {} }")) { return typeof arguments; })();

assert.sameValue(a, "SyntaxError");
assert.sameValue(b, "SyntaxError");
assert.sameValue(c, "SyntaxError");
assert.sameValue(d, "SyntaxError");
assert.sameValue(e, "SyntaxError");
assert.sameValue(f, 42);
assert.sameValue(g, 7);
assert.sameValue(h, "object");
