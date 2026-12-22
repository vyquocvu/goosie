// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Calls of one-line functions return their values to numbers and strings, leave an omitted parameter undefined, and update the number or BigInt variable they capture"
---*/

function one() { return 1; }
function second(a, b) { return b; }
function sum(seed, n) {
	let result = seed;
	for (let i = 0; i < n; i++) {
		result += one();
		result = second(8, 2) + result;
	}
	return result;
}
function counter(x) {
	function inc() { x++; }
	function dec() { x--; }
	inc();
	inc();
	return () => { dec(); dec(); inc(); return x; };
}
function omitted() { second(1, 99); return second(2) === undefined; }

assert.sameValue(sum(0, 3), 9, "a sum from a number");
assert.sameValue(sum("", 2), "2211", "a sum from a string");
assert.sameValue(omitted(), true, "an omitted parameter");
assert.sameValue(omitted(), true, "an omitted parameter again");
assert.sameValue(counter(4)(), 5, "a captured number");
assert.sameValue(counter(4n)(), 5n, "a captured BigInt");
