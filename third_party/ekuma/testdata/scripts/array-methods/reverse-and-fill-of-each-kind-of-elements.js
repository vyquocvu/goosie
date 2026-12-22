// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.reverse and fill return the receiver and work on integer, fractional, string, holey and array-like receivers, with fill taking negative and string starts"
---*/

const ints = [];
for (let i = 0; i < 100; i++) {
	ints.push(i);
}
assert.sameValue(ints.reverse(), ints);
assert.sameValue(ints[0], 99);
assert.sameValue(ints[99], 0);

const nums = [];
for (let i = 0; i < 100; i++) {
	nums.push(i + 0.5);
}
assert.sameValue(nums.reverse(), nums);
assert.sameValue(nums[0], 99.5);
assert.sameValue(nums[99], 0.5);

const strings = ["a", "b", "c"];
assert.sameValue(strings.reverse(), strings);
assert.sameValue(strings.join(), "c,b,a");

const holey = [1, , 3];
holey.reverse();
assert.sameValue(holey[0], 3);
assert.sameValue(1 in holey, false);
assert.sameValue(holey[2], 1);

const arrayLike = {0: "x", 1: "y", length: 2};
Array.prototype.reverse.call(arrayLike);
assert.sameValue(arrayLike[0], "y");
assert.sameValue(arrayLike[1], "x");

const f0 = [1, 2, 3];
assert.sameValue(f0.fill(), f0);
assert.sameValue(f0[0], undefined);
assert.sameValue(f0[2], undefined);

const f1 = new Array(100);
assert.sameValue(f1.fill(7), f1);
assert.sameValue(f1[0], 7);
assert.sameValue(f1[99], 7);

const f2 = [1, 2, 3, 4, 5];
assert.sameValue(f2.fill(9, -2), f2);
assert.sameValue(f2.join(), "1,2,3,9,9");

const f2String = [1, 2, 3, 4];
assert.sameValue(f2String.fill(8, "2"), f2String);
assert.sameValue(f2String.join(), "1,2,8,8");

const f3 = [1, 2, 3, 4, 5];
assert.sameValue(f3.fill(0, 1, 4), f3);
assert.sameValue(f3.join(), "1,0,0,0,5");
