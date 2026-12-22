// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Spread in an array literal copies string, object, mixed, integer and fractional arrays between other elements, keeps a hole before it, reads holes through Array.prototype, and uses an own or replaced iterator"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

const strings = ["alpha", "beta", "gamma", "delta"];
assertArray([...strings], ["alpha", "beta", "gamma", "delta"]);
assertArray(["head", ...strings, "tail"], ["head", "alpha", "beta", "gamma", "delta", "tail"]);

const o1 = {id: 1};
const o2 = {id: 2};
const o3 = {id: 3};
const objects = [o1, o2, o3];
assertArray([...objects], [o1, o2, o3]);
assertArray(["first", ...objects, "last"], ["first", o1, o2, o3, "last"]);

const mixed = [1, "two", null, undefined, true, o1, 3.5];
assertArray([...mixed], [1, "two", null, undefined, true, o1, 3.5]);

const ints = [];
for (let i = 0; i < 200; i++) {
	ints.push(i);
}
const nums = [];
for (let i = 0; i < 200; i++) {
	nums.push(i + 0.5);
}
const withInts = ["head", ...ints, "tail"];
assert.sameValue(withInts.length, 202);
assert.sameValue(withInts[0], "head");
assert.sameValue(withInts[1], 0);
assert.sameValue(withInts[200], 199);
assert.sameValue(withInts[201], "tail");
const withNums = ["head", ...nums, "tail"];
assert.sameValue(withNums.length, 202);
assert.sameValue(withNums[0], "head");
assert.sameValue(withNums[1], 0.5);
assert.sameValue(withNums[200], 199.5);
assert.sameValue(withNums[201], "tail");

const leadingHole = [1, , ...strings];
assert.sameValue(leadingHole.length, 6);
assert.sameValue(1 in leadingHole, false);
assert.sameValue(leadingHole[2], "alpha");
assert.sameValue(leadingHole[5], "delta");

const holey = [10, , 30];
const spreadHoley = [...holey];
assert.sameValue(spreadHoley.length, 3);
assert.sameValue(1 in spreadHoley, true);
assert.sameValue(spreadHoley[1], undefined);
Array.prototype[1] = "inherited";
try {
	assertArray(["a", ...holey, "b"], ["a", 10, "inherited", 30, "b"]);
} finally {
	delete Array.prototype[1];
}

const customOwn = ["x", "y"];
customOwn[Symbol.iterator] = function* () {
	yield "custom1";
	yield "custom2";
};
assertArray([...customOwn], ["custom1", "custom2"]);

const originalIterator = Array.prototype[Symbol.iterator];
Array.prototype[Symbol.iterator] = function* () {
	for (let i = this.length - 1; i >= 0; i--) {
		yield this[i];
	}
};
let reversed;
try {
	reversed = [...strings];
} finally {
	Array.prototype[Symbol.iterator] = originalIterator;
}
assertArray(reversed, ["delta", "gamma", "beta", "alpha"]);
