// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A BigInt sum accumulated in a loop keeps the carry that makes it grow from 512 bits to 513"
---*/

function accumulate(boundary) {
	let sum = boundary - 2n;
	for (let i = 0; i < 1; i++) {
		sum += 1n;
		sum += 1n;
		sum += boundary * 2n;
	}
	return sum;
}
const boundary = 1n << 512n;
assert.sameValue(accumulate(boundary), boundary * 3n, "the sum");
