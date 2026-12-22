// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Tail calls of a proxy through call, apply, and Reflect.apply of another realm create the argument array and the errors in that realm"
flags: [onlyStrict]
---*/

const other = $262.createRealm().global;

const p = new Proxy(() => {}, { apply(t, th, args) { return args instanceof other.Array; } });
function tReflect() { return other.Reflect.apply(p, null, [1]); }
function tCall() { return other.Function.prototype.call.call(p, null, 1); }
function tApply() { return other.Function.prototype.apply.call(p, null, [1]); }
assert.sameValue(tReflect(), true, "Reflect.apply");
assert.sameValue(tCall(), true, "Function.prototype.call");
assert.sameValue(tApply(), true, "Function.prototype.apply");

const badTrap = new Proxy(() => {}, { apply: 123 });
function tBadTrap() { return other.Reflect.apply(badTrap, null, []); }
let badTrapOther = false;
try {
	tBadTrap();
} catch (e) {
	badTrapOther = e instanceof other.TypeError;
}
assert.sameValue(badTrapOther, true, "a trap that is not callable");

const rev = Proxy.revocable(() => {}, {});
rev.revoke();
function tRevoked() { return other.Function.prototype.call.call(rev.proxy, null); }
let revokedOther = false;
try {
	tRevoked();
} catch (e) {
	revokedOther = e instanceof other.TypeError;
}
assert.sameValue(revokedOther, true, "a revoked proxy");
