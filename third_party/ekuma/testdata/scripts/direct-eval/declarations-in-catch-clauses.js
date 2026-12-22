// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Sloppy eval in catch clauses distinguishes catch bindings from enclosing bindings"
flags: [noStrict]
---*/

function throws(fn) {
	try { fn(); return "no-throw"; }
	catch (e) { return e.name; }
}
function c1() {
	var e = 1;
	let inner;
	try { throw 2; } catch (e) {
		eval("function e() { return 99; }");
		inner = e;
	}
	return inner + ":" + typeof e + ":" + e();
}
function c2() {
	var e = 1;
	try { throw 2; } catch (e) {
		eval("{ function e() { return 88; } }");
	}
	return typeof e + ":" + e();
}
function c3(e) {
	try { throw 2; } catch (e) {
		eval("function e() { return 77; }");
	}
	return typeof e + ":" + e();
}
function c4() {
	var e = 1;
	let inner;
	try { throw 2; } catch (e) {
		eval("var e = 3; inner = e;");
	}
	return inner + ":" + e;
}
function c5() {
	var e = 1;
	try { throw 2; } catch (e) {
		eval("eval('function e() { return 66; }')");
	}
	return typeof e + ":" + e();
}
function c6() {
	var e = 1;
	try { throw 2; } catch (e) {
		try { throw 3; } catch (e) {
			eval("function e() { return 55; }");
		}
	}
	return typeof e + ":" + e();
}
function c7() {
	try { throw { e: 1 }; } catch ({ e }) {
		eval("function e() {}");
	}
}
function c8() {
	{
		let e = 1;
		try { throw 2; } catch (e) {
			eval("function e() {}");
		}
	}
}

assert.sameValue(c1(), "2:function:99");
assert.sameValue(c2(), "function:88");
assert.sameValue(c3(1), "function:77");
assert.sameValue(c4(), "3:1");
assert.sameValue(c5(), "function:66");
assert.sameValue(c6(), "function:55");
assert.sameValue(throws(c7), "SyntaxError");
assert.sameValue(throws(c8), "SyntaxError");
