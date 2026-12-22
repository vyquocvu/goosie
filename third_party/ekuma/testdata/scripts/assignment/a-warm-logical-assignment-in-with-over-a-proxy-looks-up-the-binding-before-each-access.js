// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A logical OR assignment in a with statement over a proxy, in a warmed-up function, checks the binding before the read and before the store, and stores only when the value is falsy"
flags: [noStrict]
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

const events = [], object = {x: 1};
const scope = new Proxy(object, {
	has(o, k) { if (k === "x") events.push("has"); return Reflect.has(o, k); },
	get(o, k, r) {
		if (k === Symbol.unscopables) events.push("unscopables");
		if (k === "x") events.push(r === scope ? "get" : "receiver");
		return Reflect.get(o, k, r);
	},
	set(o, k, v, r) { events.push(r === scope ? "set" : "receiver"); return Reflect.set(o, k, v, r); }
});
function rhs() { events.push("rhs"); return 3; }
function assign() { with (scope) { return x ||= rhs(); } }
assign(); assign(); events.length = 0;
events.push(assign());
object.x = 0;
events.push(assign(), object.x);
assertArray(events, ["has", "unscopables", "has", "get", 1, "has", "unscopables", "has", "get", "rhs", "has", "set", 3, 3]);
