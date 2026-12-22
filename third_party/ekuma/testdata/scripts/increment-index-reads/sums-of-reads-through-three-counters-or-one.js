// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A sum of reads through three prefix-incremented counters, or through one counter three times, adds the elements in order and leaves each counter incremented"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

// 3-term stencil fusion: last + x[++i] + x[++j] + x[++k].
function stencil(x, i, j, k, last) {
	let sum = last + x[++i] + x[++j] + x[++k];
	return [sum, i, j, k];
}
function testStencil() {
	const f = [1.5, 2.5, 3.5, 4.5, 5.5, 6.5];
	const r1 = stencil(f, 0, 1, 2, 10); // 10 + 2.5 + 3.5 + 4.5 = 20.5
	const r2 = stencil(f, 0, 1, 5, 10); // out of bounds on k=6 -> NaN
	const r3 = stencil(f, 0, 1, 2, "s"); // string concat: "s2.53.54.5"
	// Same index variable reused must not mis-fuse.
	let idx = 0;
	const same = 10 + f[++idx] + f[++idx] + f[++idx]; // 10 + 2.5 + 3.5 + 4.5 = 20.5, idx=3
	assertArray(r1, [20.5, 1, 2, 3]);
	assertArray(r2, [NaN, 1, 2, 6]);
	assertArray(r3, ["s2.53.54.5", 1, 2, 3]);
	assert.sameValue(same, 20.5, "the sum through one counter");
	assert.sameValue(idx, 3, "the counter incremented three times");
}
testStencil();
