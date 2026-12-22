// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A RegExp literal in a loop that ran with the built-in test gives a new object to each read of a test getter defined later and is the receiver of its result"
flags: [noRepeat]
noRepeatReason: "it replaces RegExp.prototype.test for good"
---*/

function probe() {
	const map = new Map();
	let result = 0;
	for (let i = 0; i < 4; ++i) {
		map.set(i, i);
		if (/a/g.test("a")) ++result;
	}
	return result;
}
const original = probe();
let last;
Object.defineProperty(RegExp.prototype, "test", { get() {
	const current = this;
	const fresh = last !== current;
	last = current;
	return function() { return fresh && this === current; };
} });
assert.sameValue(original, 4, "the matches of the built-in test");
assert.sameValue(probe(), 4, "the results of the functions of the getter");
