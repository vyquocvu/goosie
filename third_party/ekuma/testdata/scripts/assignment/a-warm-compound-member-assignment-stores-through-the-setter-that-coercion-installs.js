// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A compound member assignment of a warmed-up function adds the right side read before coercion of the old value and stores through the setter of the prototype that the coercion installs"
flags: [noStrict]
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length, "length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], "element " + i);
	}
}

const events = [];
const proto = {value: 1}, o = Object.create(proto);
function add(right, change) {
	if (change) {
		const left = {valueOf() {
			events.push(this === left ? "convert" : "receiver");
			right = 99;
			Object.setPrototypeOf(o, {set value(v) { events.push(this === o, v); }});
			return 10;
		}};
		Object.defineProperty(proto, "value", {get() {
			events.push(this === o ? "get" : "receiver");
			return left;
		}});
	}
	return [o.value += right, right];
}
add(2); add(3); delete o.value;
events.push(...add(5, true), Object.hasOwn(o, "value"));
assertArray(events, ["get", "convert", true, 15, 15, 99, false]);
