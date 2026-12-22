// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "sort of each integer TypedArray type and toSorted of a subarray order the elements numerically, including the extremes of each type"
---*/

function assertElements(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

assertElements(new Int8Array([127, -128, 0, -1, 1, -128, 127, 42, -42]).sort(), [-128, -128, -42, -1, 0, 1, 42, 127, 127]);
assertElements(new Uint8Array([255, 0, 128, 127, 1, 255, 0]).sort(), [0, 0, 1, 127, 128, 255, 255]);
assertElements(new Uint8ClampedArray([255, 0, 100, 50, 200]).sort(), [0, 50, 100, 200, 255]);
assertElements(new Int16Array([32767, -32768, 0, -1, 1, -300, 300]).sort(), [-32768, -300, -1, 0, 1, 300, 32767]);
assertElements(new Uint16Array([65535, 0, 32768, 1, 1000]).sort(), [0, 1, 1000, 32768, 65535]);
assertElements(new Int32Array([2147483647, -2147483648, 0, -1, 1]).sort(), [-2147483648, -1, 0, 1, 2147483647]);
assertElements(new Uint32Array([4294967295, 0, 2147483648, 1]).sort(), [0, 1, 2147483648, 4294967295]);
assertElements(new Int8Array([99, 5, -5, 0, -99]).subarray(1, 4).toSorted(), [-5, 0, 5]);
