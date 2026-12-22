// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A BigInt sum accumulated with a product in a loop reads the sum before the product, even when the product assigns to it, and converts it after the factors"
---*/

let order = "";
const lhs = { valueOf() { order += "s"; return 10n; } };
const left = { valueOf() { order += "l"; return 2n; } };
const right = { valueOf() { order += "r"; return 3n; } };
function accumulate(lhs, left, right, replace) {
	let sum = lhs;
	for (let i = 0; i < 1; i++) {
		if (replace) sum += (sum = 100n, left) * right;
		else sum += left * right;
	}
	return sum;
}
assert.sameValue(accumulate(lhs, left, right, true), 16n, "a product that assigns to the sum");
assert.sameValue(accumulate(lhs, left, right, false), 16n, "a product");
assert.sameValue(order, "lrslrs", "the order of the conversions");
