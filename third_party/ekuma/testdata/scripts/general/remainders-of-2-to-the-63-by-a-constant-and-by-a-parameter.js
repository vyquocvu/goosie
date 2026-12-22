// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Remainders of 2 ** 63 by a constant and by a parameter after a string concatenation are exact"
---*/

// 2 ** 63 is the smallest integer above the int64 range.
function remainders(x, d) {
	const text = "" + x;
	const byConstant = x % 10, byRegister = x % d;
	return [byConstant, byRegister];
}
const [byConstant, byRegister] = remainders(2 ** 63, 1000);
assert.sameValue(byConstant, 8, "the remainder by a constant");
assert.sameValue(byRegister, 808, "the remainder by a parameter");
