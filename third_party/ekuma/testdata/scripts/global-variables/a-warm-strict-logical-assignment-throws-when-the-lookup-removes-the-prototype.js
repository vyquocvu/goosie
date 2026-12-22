// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A logical assignment to a global identifier in a warmed-up strict function throws a ReferenceError before its right side when the has trap of a proxy on the global object's prototype removes the prototype"
flags: [noStrict, noRepeat]
noRepeatReason: "it replaces the prototype of the global object"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

const events = [];
function assign() { "use strict"; volatile ||= (events.push("rhs"), 3); }
globalThis.volatile = 1;
assign(); assign(); delete globalThis.volatile;
Object.setPrototypeOf(globalThis, new Proxy({}, {
	has(o, k) {
		if (k !== "volatile") return Reflect.has(o, k);
		events.push("has");
		Object.setPrototypeOf(globalThis, null);
		return true;
	}
}));
try { assign(); } catch (e) { events.push(e instanceof ReferenceError); }
events.push(Object.hasOwn(globalThis, "volatile"));
assertArray(events, ["has", true, false]);
