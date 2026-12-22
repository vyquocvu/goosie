// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "toReversed, toSpliced and with copy dense arrays, read holes through the prototype, and keep the length read before an argument conversion shortens the array, and Array.from reads an array-like that is not iterable"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

const dense = [1, 2, 3, 4, 5];
assertArray(dense.toReversed(), [5, 4, 3, 2, 1]);
assertArray(dense.toSpliced(1, 1, 20, 21), [1, 20, 21, 3, 4, 5]);
assertArray(dense.toSpliced(1, 3, 99), [1, 99, 5]);
assertArray(dense.toSpliced(0, 5), []);
assertArray(dense.with(-2, 40), [1, 2, 3, 40, 5]);

const holed = Object.setPrototypeOf([1, , 3], Object.assign(Object.create(Array.prototype), {1: 22}));
assertArray(holed.toReversed(), [3, 22, 1]);
assertArray(holed.toSpliced(0, 0), [1, 22, 3]);
assertArray(holed.with(0, 11), [11, 22, 3]);

const shortenedByWith = [1, 2, 3];
assertArray(shortenedByWith.with({
	valueOf() {
		shortenedByWith.length = 1;
		return 2;
	},
}, 9), [1, undefined, 9]);
const shortenedByToSpliced = [1, 2, 3];
assertArray(shortenedByToSpliced.toSpliced({
	valueOf() {
		shortenedByToSpliced.length = 1;
		return 1;
	},
}, 0, 8), [1, 8, undefined, undefined]);

assertArray(Array.from({length: 4, 0: "a", 2: "c"}, (v, i) => (v ?? "_") + i), ["a0", "_1", "c2", "_3"]);
