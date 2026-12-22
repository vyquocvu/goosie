// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Masks, shifts, and sums of the elements of an integer array, a fractional array, and an Int32Array give the same results"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

function bitOps(src, dst, n) {
	var acc = 0;
	var i = 0, j = 0;
	while (--n >= 0) {
		var lo = src[i] & 0x3fff;
		var hi = src[i++] >> 14;
		var m = ((lo & 0x3fff) << 14) + hi;
		dst[j++] = m & 0xfffffff;
		acc += m & 0xff;
		acc += (hi << 2);
		acc += (lo >> 1);
	}
	return acc;
}
var srcInt = [0x12345, 0x23456, 0x34567];
var dstInt = [0, 0, 0];
var rBit1 = bitOps(srcInt, dstInt, 3);
var srcFloat = [0x12345 + 0.0, 0x23456 + 0.5, 0x34567 + 0.0];
var dstFloat = [0.5, 0.5, 0.5];
var rBit2 = bitOps(srcFloat, dstFloat, 3);
var ta = new Int32Array([0x12345, 0x23456, 0x34567]);
var dstTa = [0, 0, 0];
var rBit3 = bitOps(ta, dstTa, 3);

assert.sameValue(rBit2, rBit1, "the sum from a fractional array");
assert.sameValue(rBit3, rBit1, "the sum from an Int32Array");
assertArray(dstFloat, dstInt);
assertArray(dstTa, dstInt);
