// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "adding named properties to sliced packed arrays of inline-rounded lengths preserves slot indices"
---*/

for (const n of [12, 13, 14, 15, 16]) {
	const ints = Array.from({ length: n + 4 }, (_, i) => i);
	const nums = Array.from({ length: n + 4 }, (_, i) => i + 0.5);

	for (const src of [ints, nums]) {
		const sliced = src.slice(4);
		assert.sameValue(sliced.length, n);
		sliced.foo = 42;
		sliced.bar = 99;
		sliced.baz = "ok";
		assert.sameValue(sliced.foo, 42);
		assert.sameValue(sliced.bar, 99);
		assert.sameValue(sliced.baz, "ok");

		const [, , , , ...rest] = src;
		assert.sameValue(rest.length, n);
		rest.foo = 100;
		rest.bar = 200;
		assert.sameValue(rest.foo, 100);
		assert.sameValue(rest.bar, 200);
	}
}
