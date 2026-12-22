// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A read site that cached a miss on an object of a prototype reads the own length of a function given that prototype"
---*/

const p = {};
function getLen(o) {
	return o.length;
}
function f(a, b) {}
Object.setPrototypeOf(f, p);
getLen(Object.create(p));
assert.sameValue(getLen(f), 2);
