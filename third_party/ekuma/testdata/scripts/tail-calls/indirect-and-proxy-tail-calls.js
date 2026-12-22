// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Proper tail calls work through Reflect.apply, array-like apply, Proxy, and cross-realm call/apply"
flags: [onlyStrict]
---*/

const N = 12000;

// Reflect.apply with an array.
function fReflect(n) { return n <= 0 ? "OK" : Reflect.apply(fReflect, null, [n - 1]); }
assert.sameValue(fReflect(N), "OK");

// Function.prototype.apply with an array-like object.
function fArrayLike(n) { return n <= 0 ? "OK" : fArrayLike.apply(null, { 0: n - 1, length: 1 }); }
assert.sameValue(fArrayLike(N), "OK");

// Reflect.apply with an array-like object.
function fReflectArrayLike(n) { return n <= 0 ? "OK" : Reflect.apply(fReflectArrayLike, null, { 0: n - 1, length: 1 }); }
assert.sameValue(fReflectArrayLike(N), "OK");

// Trapless Proxy [[Call]].
const p = new Proxy(function f(n) { return n <= 0 ? "OK" : p(n - 1); }, {});
assert.sameValue(p(N), "OK");

// Proxy with a JS apply trap tail-calling the proxy.
const pTrap = new Proxy(function f(n) { return n; }, {
	apply(target, thisArg, args) {
		return args[0] <= 0 ? "OK" : pTrap(args[0] - 1);
	},
});
assert.sameValue(pTrap(N), "OK");

// Proxy with { apply: Reflect.apply }.
const pReflectTrap = new Proxy(function f(n) { return n <= 0 ? "OK" : pReflectTrap(n - 1); }, {
	apply: Reflect.apply,
});
assert.sameValue(pReflectTrap(N), "OK");

// Cross-realm Function.prototype.call, Function.prototype.apply, and Reflect.apply.
const other = $262.createRealm().global;
const otherCall = other.Function.prototype.call;
const otherApply = other.Function.prototype.apply;
const otherReflectApply = other.Reflect.apply;

function fCrossCall(n) { return n <= 0 ? "OK" : otherCall.call(fCrossCall, null, n - 1); }
assert.sameValue(fCrossCall(N), "OK");

function fCrossApply(n) { return n <= 0 ? "OK" : otherApply.call(fCrossApply, null, { 0: n - 1, length: 1 }); }
assert.sameValue(fCrossApply(N), "OK");

function fCrossReflect(n) { return n <= 0 ? "OK" : otherReflectApply(fCrossReflect, null, { 0: n - 1, length: 1 }); }
assert.sameValue(fCrossReflect(N), "OK");

// Errors thrown by cross-realm call/apply/Reflect.apply in tail position use the builtin's realm.
function badCrossApply() { return otherApply.call(() => {}, null, 123); }
let err = null;
try { badCrossApply(); } catch (e) { err = e; }
assert.sameValue(err instanceof other.TypeError, true);

function badCrossReflect() { return otherReflectApply(() => {}, null, 123); }
err = null;
try { badCrossReflect(); } catch (e) { err = e; }
assert.sameValue(err instanceof other.TypeError, true);
