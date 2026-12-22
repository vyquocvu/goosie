// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Combinators observe then and construct the species result even for losing inputs"
flags: [async]
---*/

const modified = new Promise(() => {});
let reads = 0;
Object.defineProperty(modified, "then", {
	get() {
		reads++;
		return function (resolve) {
			assert.sameValue(this, modified);
			resolve(42);
		};
	},
});
const winner = Promise.race([modified]);
assert.sameValue(reads, 1);

const loser = Promise.withResolvers();
let speciesReads = 0;
const derived = [];
class Derived extends Promise {
	constructor(executor) {
		super(executor);
		derived.push(this);
	}
	static get [Symbol.species]() { return Promise; }
}
const previous = Object.getOwnPropertyDescriptor(Promise, Symbol.species);
try {
	Object.defineProperty(Promise, Symbol.species, {
		get() { speciesReads++; return Derived; },
	});
	Promise.race([1, loser.promise]);
} finally {
	Object.defineProperty(Promise, Symbol.species, previous);
}
assert.sameValue(speciesReads, 2);
assert.sameValue(derived.length, 2);
winner.then(value => {
	assert.sameValue(value, 42);
	loser.reject("late");
	return derived[1];
}).then(value => assert.sameValue(value, undefined)).then($DONE, $DONE);
