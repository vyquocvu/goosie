// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Script and indirect eval create global properties in declaration instantiation order"
flags: [noStrict, noRepeat]
noRepeatReason: "the global bindings must not exist at the start"
---*/

function f() { return 1; }
function g() { return 2; }
function f() { return 3; }
{ function annex() {} }
var v = 1;
function topFn() {}
const ks = Object.getOwnPropertyNames(globalThis);
assert.sameValue(ks.indexOf("g") < ks.indexOf("f"), true);
assert.sameValue(ks.indexOf("topFn") < ks.indexOf("v"), true);
assert.sameValue(ks.indexOf("v") < ks.indexOf("annex"), true);
assert.sameValue(f(), 3);

(0, eval)('function ef() { return 10; } function eg() { return 20; } function ef() { return 30; } { function eAnnex() {} } var ev = 1; function eTopFn() {}');
const ke = Object.getOwnPropertyNames(globalThis);
assert.sameValue(ke.indexOf("eg") < ke.indexOf("ef"), true);
assert.sameValue(ke.indexOf("eTopFn") < ke.indexOf("ev"), true);
assert.sameValue(ke.indexOf("ev") < ke.indexOf("eAnnex"), true);
assert.sameValue(ef(), 30);
