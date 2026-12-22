// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A get trap that defines a non-writable, non-configurable property with a key made at run time and returns another value throws a TypeError"
---*/

function define(t, k) {
	Object.defineProperty(t, k, {value: 1});
}
const p = new Proxy({}, {get(t, k) { define(t, k); return 2; }});
const k = "fresh" + 1;
let error;
try {
	p[k];
} catch (e) {
	error = e;
}
assert.sameValue(error instanceof TypeError, true, "the error of the read");
