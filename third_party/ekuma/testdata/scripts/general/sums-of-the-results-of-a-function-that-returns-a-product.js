// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A loop adds up the results of a function that returns a product of a local variable"
---*/

function helper(x) {
	let y = x + 1;
	return y * 2;
}
let sum = 0;
for (let i = 0; i < 10; i++) sum += helper(i);
assert.sameValue(sum, 110);
