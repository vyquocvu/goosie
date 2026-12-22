// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The decorators of a class in sloppy code are strict mode code"
flags: [noStrict]
---*/

function syntaxErrorName(src) {
	try {
		new Function(src);
		return "no error";
	} catch (e) {
		return e.name;
	}
}
assert.sameValue(syntaxErrorName("@(010, () => {}) class C {}"), "SyntaxError", "a legacy octal literal");
assert.sameValue(syntaxErrorName("@implements class C {}"), "SyntaxError", "a reserved word");

function sloppyWrap() {
	let strictThis;
	let leakErr = "";
	@((() => {
		strictThis = (function () { return this; })();
		try {
			__sloppy_leak = 1;
		} catch (e) {
			leakErr = e.name;
		}
		return () => {};
	})())
	@eval("var __eval_leak = 42; () => {}")
	class C {}
	assert.sameValue(strictThis, undefined, "the this value of a function");
	assert.sameValue(leakErr, "ReferenceError", "an assignment to an undeclared variable");
	assert.sameValue("__sloppy_leak" in globalThis, false, "the undeclared variable");
	assert.sameValue(typeof __eval_leak, "undefined", "a var declaration of a direct eval");
}
sloppyWrap();
