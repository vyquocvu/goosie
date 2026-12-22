// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Compound assignments to the elements of an array of more than 128 integers, and an append at a constant index"
---*/

const arr = [];
for (let i = 0; i < 160; i++) arr.push(i);
for (let i = 0; i < 160; i++) arr[i] += 2;
arr[10] += 0.5;
arr[159] += 2147483647;
assert.sameValue(arr[0], 2, "an integer");
assert.sameValue(arr[10], 12.5, "a fraction");
assert.sameValue(arr[159], 2147483808, "a sum beyond the int32 range");

const a2 = [];
for (let i = 0; i < 160; i++) a2.push(i);
a2[160] = 999;
assert.sameValue(a2.length, 161, "the length after an append");
assert.sameValue(a2[160], 999, "the appended element");
