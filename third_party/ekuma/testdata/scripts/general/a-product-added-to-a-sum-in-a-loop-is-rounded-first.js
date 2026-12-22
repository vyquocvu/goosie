// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A product added to a sum in a loop is rounded to a double before the addition"
---*/

function accumulate(x, y) {
	let sum = -1;
	for (let i = 0; i < 1; i++) sum += x * y;
	return sum;
}
const delta = 2 ** -27;
assert.sameValue(accumulate(1 + delta, 1 - delta), 0, "the sum of a product that rounds to 1");
