// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A has trap that defines a non-configurable property with a key made at run time and reports it missing throws a TypeError"
---*/

function define(t, k) {
	Object.defineProperty(t, k, {value: 1});
}
const p = new Proxy({}, {has(t, k) { define(t, k); return false; }});
const k = "fresh" + 1;
let error;
try {
	k in p;
} catch (e) {
	error = e;
}
assert.sameValue(error instanceof TypeError, true, "the error of the in operator");
