// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Surplus arguments of calls from one function reach the arguments object of a strict callee, the mapped arguments object of a sloppy callee, and the arguments property of a callee"
flags: [noStrict]
---*/

function read(a) {
	"use strict";
	a += arguments[1];
	return a + arguments[2];
}
function mapped(a) {
	a += 1;
	const args = arguments;
	const inspect = () => a;
	args[0] += read(1, 2, 3);
	return [args, inspect];
}
function observe(f) { return f.arguments[2]; }
function legacy(a) { return a + observe(legacy); }
function run(seed) {
	let total = seed;
	for (let i = 0; i < 3; i++) total += read(i, 4, 5);
	const [a, inspect] = mapped(10, 20, 30);
	const [other] = {mapped}.mapped(40, 50, 60);
	return [total, a[0], a[1], a[2], inspect(), legacy(2, 7, 8), other[2]];
}
run(0);
const r = run(1);
assert.sameValue(r[0], 31, "the sum of the strict calls");
assert.sameValue(r[1], 17, "the first mapped argument");
assert.sameValue(r[2], 20, "the second mapped argument");
assert.sameValue(r[3], 30, "the third mapped argument");
assert.sameValue(r[4], 17, "the parameter mapped to the first argument");
assert.sameValue(r[5], 10, "the arguments property");
assert.sameValue(r[6], 60, "a surplus argument of a method call");
