// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Values saved from a BigInt sum accumulated in a loop, directly or through another addition, keep their values after later additions to the sum"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

function snapshots(wide) {
	let sum = wide;
	const values = [];
	for (let i = 0; i < 1; i++) {
		sum += 1n;
		values[i] = sum;
		sum += 1n;
		const left = sum + 0n;
		sum += 1n;
		const right = 0n + sum;
		sum += 1n;
		const product = wide * 0n + sum;
		sum += 1n;
		values.push(left, right, product);
	}
	values.push(sum);
	return values;
}
const wide = 1n << 80n;
assertArray(snapshots(wide).map(x => x - wide), [1n, 2n, 3n, 4n, 5n]);
