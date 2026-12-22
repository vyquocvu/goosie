// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Compound assignments to a property of objects of two shapes, and to elements of integer, fractional, and overflowing arrays at a variable and a constant index"
---*/

function bumpObj(o, d) {
	o.x += 1;
	o.x -= 1;
	o.x += 5;
	o.x += d;
	return o.x;
}
var o1 = { x: 10 }, o2 = { y: 0, x: 20 };
assert.sameValue(bumpObj(o1, 3), 18, "an object");
assert.sameValue(bumpObj(o2, 4), 29, "an object of another shape");
assert.sameValue(bumpObj(o1, 2), 25, "the first object again");

function bumpArr(a, i, d) {
	a[i] += 1;
	a[i] -= 1;
	a[i] += 5;
	a[i] += d;
	a[0] += 1;
	return a[i];
}
var ai = [1, 10, 20];
var af = [1.5, 2.5];
var ao = [1, 0x7fffffff];
assert.sameValue(bumpArr(ai, 1, 2), 17, "an element of an integer array");
assert.sameValue(ai[0], 2, "the element at a constant index of an integer array");
assert.sameValue(bumpArr(af, 1, 0.5), 8, "an element of a fractional array");
assert.sameValue(af[0], 2.5, "the element at a constant index of a fractional array");
assert.sameValue(bumpArr(ao, 1, 1), 2147483653, "an element that leaves the int32 range");
