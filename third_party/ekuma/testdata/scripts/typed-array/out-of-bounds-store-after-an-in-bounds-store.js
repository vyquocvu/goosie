// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Consecutive typed array stores ignore negative indices and offsets beyond 32 bits"
---*/

const i32 = new Int32Array(4);
const u32 = new Uint32Array(4);
const f64 = new Float64Array(4);
// Passing the values as parameters lets the compiler emit both indexed stores together.
function writeI32(a, x, y) {
	a[0] = x;
	a[1073741824] = y;
}
function writeI32NearWrap(a, x, y) {
	a[1] = x;
	a[1073741823] = y;
}
function writeI32Neg(a, x, y) {
	a[2] = x;
	a[-1] = y;
}
function writeF64(a, x, y) {
	a[0] = x;
	a[536870912] = y;
}
function writeF64NearWrap(a, x, y) {
	a[1] = x;
	a[536870911] = y;
}
function writeF64Neg(a, x, y) {
	a[2] = x;
	a[-1] = y;
}
writeI32(i32, 42, 99);
writeI32NearWrap(i32, 7, 88);
writeI32Neg(i32, 13, 77);
writeI32(u32, 42, 99);
writeI32NearWrap(u32, 7, 88);
writeF64(f64, 3.5, 9.5);
writeF64NearWrap(f64, 2.5, 8.5);
writeF64Neg(f64, 1.5, 7.5);
assert.sameValue(i32[0], 42);
assert.sameValue(i32[1], 7);
assert.sameValue(i32[2], 13);
assert.sameValue(u32[0], 42);
assert.sameValue(u32[1], 7);
assert.sameValue(f64[0], 3.5);
assert.sameValue(f64[1], 2.5);
assert.sameValue(f64[2], 1.5);
