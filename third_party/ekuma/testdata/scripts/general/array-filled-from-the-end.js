// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "array filled from the end"
flags: [noStrict]
---*/

var a = []; for (var i = 199; i >= 0; i--) { a[i] = i * 2; if (i === 150) a.x = "x"; }
var k = Object.keys(a);
var d = Object.getOwnPropertyDescriptor(a, 180);
assert.sameValue(a.length, 200);
assert.sameValue(a[0], 0);
assert.sameValue(a[17], 34);
assert.sameValue(a[199], 398);
assert.sameValue(k.length, 201);
assert.sameValue(k[0], "0");
assert.sameValue(k[1], "1");
assert.sameValue(k[199], "199");
assert.sameValue(k[200], "x");
assert.sameValue(a.indexOf(300), 150);
assert.sameValue(a.lastIndexOf(2), 1);
assert.sameValue(d.value, 360);
assert.sameValue(d.writable, true);
assert.sameValue(d.enumerable, true);
assert.sameValue(d.configurable, true);
