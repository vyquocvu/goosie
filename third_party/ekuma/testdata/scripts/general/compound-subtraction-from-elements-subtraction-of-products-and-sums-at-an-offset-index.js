// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Compound subtraction from fractional, integer and string elements, a subtraction of a product and a sum of elements read at an offset index give the results of the separate operations"
---*/

const nums = new Array(20);
for (let i = 0; i < 20; i++) {
	nums[i] = i + 0.5;
}
for (let i = 0; i < 20; i++) {
	nums[i] -= 0.5;
	nums[i] -= i;
}
nums[0] -= 1;
assert.sameValue(nums[0], -1);
assert.sameValue(nums[19], 0);

const ints = [];
for (let i = 0; i < 150; i++) {
	ints.push(i);
}
ints[10] -= 3;
ints[11] -= 4.5;
assert.sameValue(ints[10], 7);
assert.sameValue(ints[11], 6.5);

const boxed = ["10", 20, 30];
boxed[0] -= 3;
boxed[1] -= 5;
assert.sameValue(boxed[0], 7);
assert.sameValue(boxed[1], 15);

function mulSub(a, b, c) {
	return a - b * c;
}
const dst = new Array(20);
for (let i = 0; i < 20; i++) {
	dst[i] = 0;
}
for (let i = 0; i < 20; i++) {
	dst[i] = 100.5 - i * 2.5;
}
assert.sameValue(mulSub(10, 2, 3), 4);
assert.sameValue(dst[0], 100.5);
assert.sameValue(dst[10], 75.5);
assert.sameValue(100n - 3n * 7n, 79n);
assert.sameValue(mulSub("20", "3", "4"), 8);

function sumAtOffset(arr, off) {
	let s = 0;
	for (let i = 0; i < 10; i++) {
		s += arr[i + off];
	}
	return s;
}
const a = new Array(20);
for (let i = 0; i < 20; i++) {
	a[i] = i * 1.5;
}
assert.sameValue(sumAtOffset(a, 5), 142.5);
assert.sameValue(a[10 + 100], undefined);
assert.sameValue(a[1 + 0.5], undefined);
