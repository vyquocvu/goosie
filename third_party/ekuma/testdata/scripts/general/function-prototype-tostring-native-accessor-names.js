// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Function.prototype.toString returns valid NativeFunction syntax for native accessors"
---*/

const sBadSpace = Symbol("a b");
const sBadSyntax = Symbol("](){}");
const sComma = Symbol("a, b");
const sInjection = Symbol("a](){}, b");
const sValid = Symbol("ok");

let privGet, privSet;
function capturePrivate(target) {
	privGet = target.get;
	privSet = target.set;
}

class C {
	accessor ["set foo"] = 1;
	accessor ["[bad syntax"] = 2;
	accessor [sBadSpace] = 3;
	accessor [sBadSyntax] = 4;
	accessor [sComma] = 5;
	accessor [sInjection] = 6;
	accessor [sValid] = 7;
	accessor bar = 8;
	accessor 0 = 9;
	accessor 42 = 10;
	accessor 1.5 = 11;
	accessor ["0n"] = 12;
	accessor ["1e5"] = 13;
	accessor ["0x10"] = 14;
	accessor ["'ok'"] = 15;
	accessor ['"ok"'] = 16;
	accessor ["\\u0061"] = 17;
	accessor ["if"] = 18;
	accessor ["-1"] = 19;
	accessor ["a b"] = 20;
	accessor ["010"] = 21;
	accessor ["'\\07'"] = 22;
	accessor [" 0"] = 23;
	accessor ["0 "] = 24;
	accessor ["[1] // ]"] = 25;
	@capturePrivate accessor #priv = 26;
}

const fallback = "function () { [native code] }";
for (const key of [
	"set foo", "[bad syntax", sBadSpace, sBadSyntax, sComma, sInjection,
	"-1", "a b", "010", "'\\07'", " 0", "0 ", "[1] // ]",
]) {
	const d = Object.getOwnPropertyDescriptor(C.prototype, key);
	assert.sameValue(d.get.toString(), fallback);
	assert.sameValue(d.set.toString(), fallback);
}
assert.sameValue(privGet.toString(), fallback);
assert.sameValue(privSet.toString(), fallback);

const dValid = Object.getOwnPropertyDescriptor(C.prototype, sValid);
assert.sameValue(dValid.get.toString(), "function get [ok]() { [native code] }");
assert.sameValue(dValid.set.toString(), "function set [ok]() { [native code] }");

for (const [key, rendered] of [
	["bar", "bar"],
	[0, "0"],
	[42, "42"],
	[1.5, "1.5"],
	["0n", "0n"],
	["1e5", "1e5"],
	["0x10", "0x10"],
	["'ok'", "'ok'"],
	['"ok"', '"ok"'],
	["\\u0061", "\\u0061"],
	["if", "if"],
]) {
	const d = Object.getOwnPropertyDescriptor(C.prototype, key);
	assert.sameValue(d.get.toString(), "function get " + rendered + "() { [native code] }");
	assert.sameValue(d.set.toString(), "function set " + rendered + "() { [native code] }");
}

assert.sameValue(Array.prototype[Symbol.iterator].toString(), "function values() { [native code] }");
assert.sameValue(String.prototype[Symbol.iterator].toString(), "function [Symbol.iterator]() { [native code] }");
