// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Iterator.prototype.chunks and windows take sizes up to 2 ** 32 - 1, chunks throws a RangeError for sizes outside that range, and windows throws a TypeError for a size that is not an integer"
---*/

function assertChunks(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i].length, expected[i].length);
		for (let j = 0; j < expected[i].length; j++) {
			assert.sameValue(actual[i][j], expected[i][j]);
		}
	}
}
function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}

for (const size of [2 ** 31, 2 ** 32 - 1]) {
	assertChunks([...[1, 2, 3].values().chunks(size)], [[1, 2, 3]]);
	assertChunks([...[1, 2, 3].values().windows(size)], []);
	assertChunks([...[1, 2, 3].values().windows(size, "allow-partial")], [[1, 2, 3]]);
}
for (const size of [0, -1, 2 ** 32]) {
	assert.sameValue(thrown(() => [1].values().chunks(size)), RangeError);
}
for (const size of [1.5, NaN, Infinity]) {
	assert.sameValue(thrown(() => [1].values().windows(size)), TypeError);
}
