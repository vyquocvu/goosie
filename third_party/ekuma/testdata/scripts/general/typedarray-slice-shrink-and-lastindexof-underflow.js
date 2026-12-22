// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "TypedArray.prototype.slice handles resizable buffer shrink below start and lastIndexOf clamps large negative fromIndex"
---*/

{
	const ab = new ArrayBuffer(10, { maxByteLength: 20 });
	const ta = new Uint8Array(ab);
	for (let i = 0; i < 10; i++) {
		ta[i] = i + 1;
	}
	ta.constructor = {
		[Symbol.species]: function (len) {
			ab.resize(3);
			return new Uint8Array(len);
		},
	};
	const out = ta.slice(5, 10);
	assert.sameValue(out.length, 5);
	for (let i = 0; i < out.length; i++) {
		assert.sameValue(out[i], 0);
	}
}

{
	const ta = new Uint8Array([1, 2, 3]);
	assert.sameValue(ta.lastIndexOf(1, -1e20), -1);
	assert.sameValue(ta.lastIndexOf(1, -1e308), -1);
	assert.sameValue(ta.lastIndexOf(1, -Infinity), -1);
}
