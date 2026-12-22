// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An assignment of a warmed-up function resolves a deleted global target before unary coercion creates it, so sloppy code stores the value and strict code throws a ReferenceError"
---*/

var strict = (function () { return this === undefined; })();

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

let events = [];
function assign(v) { late = -v; }
globalThis.late = 0;
assign(1); assign(2);
delete globalThis.late;
let v = {valueOf() {
	events.push(this === v);
	globalThis.late = 12;
	return 3;
}};
try { assign(v); } catch (e) { events.push(e instanceof ReferenceError); }
events.push(globalThis.late);
assertArray(events, strict ? [true, true, 12] : [true, -3]);
