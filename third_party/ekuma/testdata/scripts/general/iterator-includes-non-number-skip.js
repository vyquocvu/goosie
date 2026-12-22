// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Iterator.prototype.includes rejects non-number fromIndex with TypeError and closes the iterator"
---*/

for (const bad of ["1", {}, null, true]) {
	let closed = false;
	const it = {
		__proto__: Iterator.prototype,
		next() {
			return { value: 1, done: false };
		},
		return() {
			closed = true;
			return { value: undefined, done: true };
		},
	};
	let threw = false;
	try {
		it.includes(1, bad);
	} catch (e) {
		threw = e instanceof TypeError;
	}
	assert.sameValue(threw, true);
	assert.sameValue(closed, true);
}
