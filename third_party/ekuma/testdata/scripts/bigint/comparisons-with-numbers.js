// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Comparisons of BigInts with Numbers are exact for zeros, fractions near integers, powers of two and values beyond the Number range, and false against NaN"
---*/

const big = 1n << 1024n;
const huge = 1n << 2000n;
const p100 = 1n << 100n;
for (const [actual, expected] of [
	[0n == 0, true],
	[0n == -0, true],
	[0n < 0, false],
	[0n > 0, false],
	[0n < 1e-320, true],
	[0n > -1e-320, true],
	[1n > 0, true],
	[1n > 0.5, true],
	[1n > 0.9999999999999999, true],
	[1n < 1.5, true],
	[-1n < 0, true],
	[-1n < -0.5, true],
	[-1n > -1.5, true],
	[big > Number.MAX_VALUE, true],
	[big == Number.MAX_VALUE, false],
	[-big < -Number.MAX_VALUE, true],
	[big - 1n > Number.MAX_VALUE, true],
	[p100 == 2 ** 100, true],
	[p100 > 2 ** 99, true],
	[p100 < 2 ** 101, true],
	[-p100 < -(2 ** 99), true],
	[-p100 > -(2 ** 101), true],
	[huge > -1.5, true],
	[-huge < 1.5, true],
	[huge < Infinity, true],
	[-huge > -Infinity, true],
	[huge < NaN, false],
	[huge > NaN, false],
	[huge == NaN, false],
]) {
	assert.sameValue(actual, expected);
}
