// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A lexical or function declaration named arguments shadows the arguments object, and a var declaration does not, with simple and destructured parameters"
flags: [noStrict]
---*/

function catchName(fn) {
	try {
		fn();
		return "ok";
	} catch (e) {
		return e.name;
	}
}

function fConst() { const arguments = 1; arguments = 2; return arguments; }
assert.sameValue(catchName(fConst), "TypeError", "an assignment to a const declaration");

function fUsing() { using arguments = { [Symbol.dispose]() {} }; arguments = 2; }
assert.sameValue(catchName(fUsing), "TypeError", "an assignment to a using declaration");

function fEvalTDZ(a) { eval("arguments[0] = 999"); let arguments = "local"; return a; }
assert.sameValue(catchName(() => fEvalTDZ(55)), "ReferenceError", "an eval before a let declaration");

function fEvalRedecl() { let arguments = 2; eval("var arguments = 1;"); return arguments; }
assert.sameValue(catchName(fEvalRedecl), "SyntaxError", "an eval that declares a var over a let declaration");

function fVar(a) { var arguments; return arguments[0]; }
assert.sameValue(fVar(7), 7, "a var declaration");

function fParamDefault(a = arguments[0]) { let arguments = 10; return a + arguments; }
assert.sameValue(fParamDefault(5), 15, "a parameter default before a let declaration in the body");

function fPatternLet([a]) { let arguments = 10; return a + arguments; }
assert.sameValue(fPatternLet([1], 2, 3), 11, "a let declaration after a destructured parameter");

function fPatternFunction({a}) { function arguments() { return 20; } return a + arguments(); }
assert.sameValue(fPatternFunction({a: 2}, 9, 9), 22, "a function declaration after a destructured parameter");

function fPatternVar([a]) { var arguments; return a + arguments.length; }
assert.sameValue(fPatternVar([3], 9, 9), 6, "a var declaration after a destructured parameter");

function fPatternDefault({a = arguments.length}) { let arguments = 40; return a + arguments; }
assert.sameValue(fPatternDefault({}, 9, 9), 43, "a default in a destructured parameter before a let declaration");

function fPatternKey({[arguments[1]]: a}) { let arguments = 50; return a + arguments; }
assert.sameValue(fPatternKey({k: 5}, "k"), 55, "a computed key in a destructured parameter before a let declaration");

function fPatternEval([a]) { let arguments = 60; return a + eval("arguments"); }
assert.sameValue(fPatternEval([6], 9, 9), 66, "an eval after a destructured parameter reads a let declaration");
