// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An exhausted built-in iterator of each kind returns done results from its own next method again and again, and the next method of every other kind throws a TypeError for it"
---*/

function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}
function exhausted(it) {
	for (const v of it) {}
	return it;
}

const nonGlobalRegExpIterator = /a/[Symbol.matchAll]("a");
nonGlobalRegExpIterator.next();

const entries = [
	[exhausted(new Map([[1, 2]]).entries()), Object.getPrototypeOf(new Map().values()).next],
	[exhausted(new Set([1]).entries()), Object.getPrototypeOf(new Set().values()).next],
	[exhausted("a"[Symbol.iterator]()), Object.getPrototypeOf(""[Symbol.iterator]()).next],
	[exhausted([1].entries()), Object.getPrototypeOf([].values()).next],
	[exhausted([1].values().map((x) => x + 1)), Object.getPrototypeOf([].values().map((x) => x)).next],
	[exhausted("a".matchAll(/a/g)), Object.getPrototypeOf("".matchAll(/a/g)).next],
	[nonGlobalRegExpIterator, Object.getPrototypeOf("".matchAll(/a/g)).next],
];

for (const [it, ownNext] of entries) {
	for (let i = 0; i < 2; i++) {
		const r = ownNext.call(it);
		assert.sameValue(r.done, true);
		assert.sameValue(r.value, undefined);
	}
	for (const [, otherNext] of entries) {
		if (otherNext !== ownNext) {
			assert.sameValue(thrown(() => otherNext.call(it)), TypeError);
		}
	}
}
