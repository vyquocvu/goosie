// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An array destructuring assignment of a warmed-up function keeps the old value of a target whose iterator result value getter throws, and does not close the iterator"
flags: [noStrict]
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

const marker = {}, events = [];
function bind(it) {
	let first = "old", second = "old";
	try { [first, second] = it; } catch (e) { events.push(e === marker); }
	return [first, second];
}
bind([1, 2]); bind([3, 4]);
let count = 0;
const it = {
	[Symbol.iterator]() { events.push(this === it); return this; },
	next() {
		events.push(this === it);
		if (++count === 1) return {value: 5};
		return {get value() { events.push("value"); throw marker; }};
	},
	return() { events.push("close"); return {}; }
};
events.push(...bind(it));
assertArray(events, [true, true, true, "value", true, 5, "old"]);
