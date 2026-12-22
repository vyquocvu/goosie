// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.copyWithin copies overlapping and disjoint ranges of integer and fractional elements, skips accessors of the prototype for present elements, goes through them for holes, reads own accessors, and stops at a length that an argument shortened"
---*/

function ints() {
	const a = [];
	for (let i = 0; i < 200; i++) {
		a.push(i);
	}
	return a;
}

const forward = ints().copyWithin(0, 50, 150);
assert.sameValue(forward[0], 50);
assert.sameValue(forward[99], 149);
assert.sameValue(forward[100], 100);

const backward = ints().copyWithin(50, 0, 100);
assert.sameValue(backward[0], 0);
assert.sameValue(backward[50], 0);
assert.sameValue(backward[149], 99);
assert.sameValue(backward[150], 150);

const disjoint = ints().copyWithin(120, 10, 40);
assert.sameValue(disjoint[120], 10);
assert.sameValue(disjoint[149], 39);
assert.sameValue(disjoint[150], 150);

const nums = [1.5, -0, NaN, 4.5, 5.5, 6.5, 7.5, 8.5, 9.5, 10.5, 11.5, 12.5, 13.5, 14.5, 15.5, 16.5, 17.5, 18.5];
nums.copyWithin(2, 0, 4);
assert.sameValue(nums[2], 1.5);
assert.sameValue(nums[3], -0);
assert.sameValue(nums[4], NaN);
assert.sameValue(nums[5], 4.5);

let protoAccessorCalls = 0;
const proto = Object.create(Array.prototype);
Object.defineProperty(proto, 1, {
	get() {
		protoAccessorCalls++;
		return "proto";
	},
	set(v) {
		protoAccessorCalls++;
	},
});

const dense = ["a", "b", "c", "d", "e"];
Object.setPrototypeOf(dense, proto);
dense.copyWithin(1, 3, 5);
assert.sameValue(protoAccessorCalls, 0);
assert.sameValue(dense.length, 5);
for (const [i, v] of ["a", "d", "e", "d", "e"].entries()) {
	assert.sameValue(Object.hasOwn(dense, i), true);
	assert.sameValue(dense[i], v);
}

const holey = ["a", , "c", "d"];
Object.setPrototypeOf(holey, proto);
holey.copyWithin(0, 1, 3);
assert.sameValue(protoAccessorCalls, 2);
assert.sameValue(holey[0], "proto");
assert.sameValue(Object.hasOwn(holey, 1), false);

let ownGets = 0;
const withAccessor = [1, 2, 3];
Object.defineProperty(withAccessor, 0, {
	get() {
		ownGets++;
		return 99;
	},
	configurable: true,
});
withAccessor.copyWithin(1, 0, 2);
assert.sameValue(ownGets, 1);
assert.sameValue(withAccessor[1], 99);
assert.sameValue(withAccessor[2], 2);

const shortened = [10, 20, 30, 40];
shortened.copyWithin({
	valueOf() {
		shortened.length = 1;
		return 0;
	},
}, 2);
assert.sameValue(shortened.length, 1);
assert.sameValue(0 in shortened, false);
