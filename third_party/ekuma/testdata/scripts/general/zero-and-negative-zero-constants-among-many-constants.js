// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Variables initialized with 0 and -0 in a function with many other constants keep the sign of their zero"
---*/

(function () {
	let s = 0;
	s += 1.5 + 2.5 + 3.5 + 4.5 + 5.5 + 6.5 + 7.5 + 8.5;
	s += 9.5 + 10.5 + 11.5 + 12.5 + 13.5 + 14.5 + 15.5 + 16.5;
	s += 17.5 + 18.5;
	let a = -0, b = -0, c = 0, d = 0;
	assert.sameValue(a, -0);
	assert.sameValue(b, -0);
	assert.sameValue(c, 0);
	assert.sameValue(d, 0);
	assert.sameValue(Object.is(a, c), false);
	assert.sameValue(1 / a, -Infinity);
	assert.sameValue(1 / c, Infinity);
	assert.sameValue(0 / 0, NaN);
	assert.sameValue(s, 180);
})();
