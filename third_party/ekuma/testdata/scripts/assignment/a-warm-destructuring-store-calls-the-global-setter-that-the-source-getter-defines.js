// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A destructuring assignment to a global identifier in a warmed-up strict function stores through the setter that the inherited getter of the source defines on the global object"
flags: [noStrict]
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

let events = [];
const proto = {field: 1}, child = Object.create(proto);
globalThis.target = 0;
function copy() { "use strict"; ({field: target} = child); }
copy(); copy();
Object.defineProperty(proto, "field", {get() {
	events.push(this === child);
	Object.defineProperty(globalThis, "target", {set(v) {
		events.push(this === globalThis, v);
	}, configurable: true});
	return 4;
}});
copy(); copy();
events.push(target);
assertArray(events, [true, true, 4, true, true, 4, undefined]);
