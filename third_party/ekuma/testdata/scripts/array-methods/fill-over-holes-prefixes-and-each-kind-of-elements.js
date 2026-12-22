// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.fill stores its value over holes, after a prefix of elements and over elements of each kind, keeps the elements outside its range and runs a setter of Array.prototype for a hole"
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
		const v = f(i);
		if (v !== hole) {
			a[i] = v;
		}
	}
	a.length = n;
	return a;
}
const hole = {};
function ints(n) {
	return elements(n, (i) => i);
}

for (const n of [10, 100, 1000, 70000]) {
	assertElements(new Array(n).fill(0), elements(n, () => 0));
}
for (const v of [-0, NaN, 2 ** 31, 0.5, "x"]) {
	assertElements(new Array(1000).fill(v), elements(1000, () => v));
}
assertElements(new Array(100).fill(1, 10, 20), elements(100, (i) => i >= 10 && i < 20 ? 1 : hole));
{
	const a = new Array(200);
	a[0] = "s";
	a[1] = 1.5;
	a[2] = 3;
	assertElements(a.fill(4, 3), elements(200, (i) => i < 3 ? ["s", 1.5, 3][i] : 4));
}
for (const v of [7, 0.5, -0, 2 ** 31]) {
	const a = new Array(200);
	a[0] = 1;
	a[1] = 2;
	assertElements(a.fill(v, 2), elements(200, (i) => i < 2 ? i + 1 : v));
}
for (const v of [7, 0.5]) {
	const a = elements(200, (i) => i < 100 ? i : "s");
	assertElements(a.fill(v, 100), elements(200, (i) => i < 100 ? i : v));
}
for (const v of [-1, 0.25, -0, "x"]) {
	assertElements(ints(200).fill(v, 50, 150), elements(200, (i) => i >= 50 && i < 150 ? v : i));
}
{
	const a = elements(200, (i) => i + 0.5);
	assertElements(a.fill(7, 50, 150), elements(200, (i) => i >= 50 && i < 150 ? 7 : i + 0.5));
}
{
	const objects = elements(200, (i) => ({ i }));
	const a = objects.slice();
	assertElements(a.fill(7, 50, 150), elements(200, (i) => i >= 50 && i < 150 ? 7 : objects[i]));
}
{
	const a = ints(100);
	a.length = 300;
	assertElements(a.fill(9, 50), elements(300, (i) => i < 50 ? i : 9));
}
{
	const stored = [];
	const own = ints(200);
	const expected = elements(100, (i) => i === 5 ? hole : 1);
	Object.defineProperty(Array.prototype, 5, {
		configurable: true,
		get() { return 500; },
		set(v) { stored.push(v); },
	});
	try {
		const a = new Array(100).fill(1);
		assert.sameValue(stored.length, 1);
		assert.sameValue(stored[0], 1);
		assertElements(a, expected);
		assert.sameValue(a[5], 500);
		own.fill(0.5);
		assert.sameValue(stored.length, 1, "no setter for an own element");
		assert.sameValue(own[5], 0.5);
	} finally {
		delete Array.prototype[5];
	}
}
