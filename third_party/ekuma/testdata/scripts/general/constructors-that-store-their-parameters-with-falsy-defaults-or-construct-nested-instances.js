// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Constructors that store their parameters, default falsy and missing arguments, or construct nested instances, called from functions that return the new instance"
---*/

function Pair(a, b) { this.a = a; this.b = b; }
function Vec(x, y, z) {
	this.x = (x ? x : 0);
	this.y = (y ? y : 0);
	this.z = (z ? z : 0);
}
function makeVec(x, y, z) { return new Vec(x, y, z); }
function makeTree(x) { return new Pair(new Pair(x, x + 1), new Pair(x + 2, x + 3)); }

let v0, v1, v2, tr;
for (let i = 0; i < 4; i++) {
	v0 = makeVec(0, NaN, "");
	v1 = makeVec(1.5, -2.5, 3.5);
	v2 = makeVec(true);
	tr = makeTree(i);
}
assert.sameValue(v0.x, 0, "a zero argument");
assert.sameValue(v0.y, 0, "a NaN argument");
assert.sameValue(v0.z, 0, "an empty string argument");
assert.sameValue(v1.x, 1.5, "the first truthy argument");
assert.sameValue(v1.y, -2.5, "the second truthy argument");
assert.sameValue(v1.z, 3.5, "the third truthy argument");
assert.sameValue(v2.x, true, "a true argument");
assert.sameValue(v2.y, 0, "the first missing argument");
assert.sameValue(v2.z, 0, "the second missing argument");
assert.sameValue(tr.a.a, 3, "the first value of the first nested instance");
assert.sameValue(tr.a.b, 4, "the second value of the first nested instance");
assert.sameValue(tr.b.a, 5, "the first value of the second nested instance");
assert.sameValue(tr.b.b, 6, "the second value of the second nested instance");
