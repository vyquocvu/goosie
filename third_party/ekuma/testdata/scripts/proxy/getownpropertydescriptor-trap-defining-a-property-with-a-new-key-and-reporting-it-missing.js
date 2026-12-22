// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A getOwnPropertyDescriptor trap that defines a non-configurable property with a key made at run time and reports it missing throws a TypeError"
---*/

function define(t, k) {
	Object.defineProperty(t, k, {value: 1});
}
const p = new Proxy({}, {getOwnPropertyDescriptor(t, k) { define(t, k); return undefined; }});
const k = "fresh" + 1;
let error;
try {
	Object.hasOwn(p, k);
} catch (e) {
	error = e;
}
assert.sameValue(error instanceof TypeError, true, "the error of Object.hasOwn");
