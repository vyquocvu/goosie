// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "toReversed, toSpliced and with copy short arrays of mixed elements, short holey arrays and long integer and fractional arrays spliced down to a few elements, and with throws a RangeError past the end"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(Object.hasOwn(actual, i), true);
		assert.sameValue(actual[i], expected[i]);
	}
}

const a = [1, "b", 3, "d"];
const reversed = a.toReversed();
assert.sameValue(reversed === a, false);
assertArray(reversed, ["d", 3, "b", 1]);
assertArray(a, [1, "b", 3, "d"]);
assertArray([].toReversed(), []);
assertArray(a.toSpliced(1, 2, "x", "y", "z"), [1, "x", "y", "z", "d"]);
assertArray(a.toSpliced(0, 4), []);
assertArray(a.with(-1, 99), [1, "b", 3, 99]);
assert.sameValue(a[3], "d");

const ints = [];
for (let i = 0; i < 200; i++) {
	ints.push(i);
}
assertArray(ints.toSpliced(2, 196, 999), [0, 1, 999, 198, 199]);

const nums = [];
for (let i = 0; i < 200; i++) {
	nums.push(i + 0.5);
}
assertArray(nums.toSpliced(1, 198, "mid"), [0.5, "mid", 199.5]);

// The copies have undefined for the holes.
const holey = [1, , 3];
assertArray(holey.toReversed(), [3, undefined, 1]);
assertArray(holey.with(0, 10), [10, undefined, 3]);

let error;
try {
	a.with(4, 0);
} catch (e) {
	error = e;
}
assert.sameValue(error.constructor, RangeError);
