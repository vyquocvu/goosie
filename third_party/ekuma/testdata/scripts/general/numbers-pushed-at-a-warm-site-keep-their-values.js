// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "arrays of numbers pushed at a warm site keep their values as their storage changes"
---*/

// After two calls, the push site reserves room from the lengths that they reached, moving
// the elements twice in each later call.
function build(value) {
	const a = [];
	for (let i = 0; i < 200; i++) a.push(value(i));
	return a;
}

const cases = [
	{name: "integers", value: (i) => i},
	{name: "negative zero first", value: (i) => (i === 0 ? -0 : i)},
	{name: "NaN among the first elements", value: (i) => (i === 3 ? NaN : i)},
	{name: "negative zero after the first move", value: (i) => (i === 20 ? -0 : i)},
	{name: "fraction after the second move", value: (i) => (i === 100 ? 0.5 : i)},
	{name: "string after the second move", value: (i) => (i === 100 ? "s" : i)},
];
for (const c of cases) {
	for (let k = 0; k < 4; k++) {
		const a = build(c.value);
		assert.sameValue(a.length, 200, c.name);
		for (let i = 0; i < 200; i++) {
			assert.sameValue(a[i], c.value(i), c.name + ", element " + i);
		}
	}
}
