// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "difference copies the set before a has method of a larger other set changes it, and symmetricDifference skips repeated keys of the other set and sees a deletion from the set during the iteration"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

const s = new Set([1, 2, 3]);
assertArray([...s.difference({
	size: 5,
	has(v) {
		if (v === 1) {
			s.delete(2);
			s.add(4);
		}
		return v === 1;
	},
	keys() {
		throw new Test262Error("keys is called");
	},
})], [2, 3]);

const a = new Set([1, 2, 3]);
assertArray([...a.symmetricDifference({
	size: 4,
	has() {
		throw new Test262Error("has is called");
	},
	keys() {
		const seq = [2, 2, 4, 4, 3];
		let i = 0;
		return {
			next() {
				if (i === 4) {
					a.delete(3);
				}
				if (i < seq.length) {
					return {value: seq[i++], done: false};
				}
				return {value: undefined, done: true};
			},
		};
	},
})], [1, 3, 4]);
