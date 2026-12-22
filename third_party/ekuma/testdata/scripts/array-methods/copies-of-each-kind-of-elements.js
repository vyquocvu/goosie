// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.toReversed, toSpliced and with copy elements of each kind with the new elements, read holes and inherited elements, and keep negative zeros"
---*/

// The elements that expected lacks are holes.
function assertElements(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(Object.hasOwn(actual, i), Object.hasOwn(expected, i));
		assert.sameValue(actual[i], expected[i]);
	}
}
function elements(n, f) {
	const a = [];
	for (let i = 0; i < n; i++) {
		a[i] = f(i);
	}
	return a;
}
const objects = elements(300, (i) => ({ i }));
const kinds = [
	(i) => i,
	(i) => i + 0.5,
	(i) => i % 4 ? i : objects[i],
];

for (const f of kinds) {
	for (const n of [10, 200]) {
		const a = elements(n, f);
		assertElements(a.toReversed(), elements(n, (i) => f(n - 1 - i)));
		assertElements(a, elements(n, f));
		for (const v of [7, 0.5, -0, NaN, "x"]) {
			const spliced = elements(n - 3, (i) => i < 3 ? f(i) : i === 3 ? v : i === 4 ? 1 : f(i + 3));
			assertElements(a.toSpliced(3, 5, v, 1), spliced);
			assertElements(a.with(3, v), elements(n, (i) => i === 3 ? v : f(i)));
			assertElements(a.with(-1, v), elements(n, (i) => i === n - 1 ? v : f(i)));
		}
		assertElements(a.toSpliced(), elements(n, f));
		assertElements(a.toSpliced(0), []);
		assertElements(a.toSpliced(n, 0, -0), elements(n + 1, (i) => i < n ? f(i) : -0));
		assertElements(a.toSpliced(0, n - 1), [f(n - 1)]);
	}

	const h = elements(200, f);
	delete h[5];
	h.length = 300;
	assertElements(h.toReversed(), elements(300, (i) => i < 100 || i === 294 ? undefined : f(299 - i)));
	assertElements(h.toSpliced(1, 1), elements(299, (i) => i === 4 || i >= 199 ? undefined : f(i < 1 ? i : i + 1)));
	assertElements(h.with(0, 1), elements(300, (i) => i === 0 ? 1 : i === 5 || i >= 200 ? undefined : f(i)));
	Array.prototype[5] = "p5";
	Array.prototype[250] = "p250";
	try {
		assertElements(h.toReversed(), elements(300, (i) => i === 294 ? "p5" : i === 49 ? "p250" : i < 100 ? undefined : f(299 - i)));
		assertElements(h.with(0, 1), elements(300, (i) => i === 0 ? 1 : i === 5 ? "p5" : i === 250 ? "p250" : i >= 200 ? undefined : f(i)));
	} finally {
		delete Array.prototype[5];
		delete Array.prototype[250];
	}
}
