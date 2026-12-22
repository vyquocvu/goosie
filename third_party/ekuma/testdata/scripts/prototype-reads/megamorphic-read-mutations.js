// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Megamorphic property reads observe deletion, getters, prototype changes, non-writable updates, proxies, and primitives"
---*/

function readX(o) {
	return o.x;
}

function makeShapes(k) {
	const list = [];
	for (let j = 0; j < k; j++) {
		const o = {};
		for (let q = 0; q < j; q++) {
			o["p" + q] = q;
		}
		o.x = j + 1;
		list.push(o);
	}
	return list;
}

// Warm the site across 20 shapes (both cycling and repeated runs).
const objs = makeShapes(20);
for (let round = 0; round < 4; round++) {
	for (let j = 0; j < objs.length; j++) {
		assert.sameValue(readX(objs[j]), j + 1);
		assert.sameValue(readX(objs[j]), j + 1);
	}
}

// Delete an own property on one shape.
delete objs[5].x;
assert.sameValue(readX(objs[5]), undefined);
assert.sameValue(readX(objs[5]), undefined);

// Redefine a data property as a getter.
let getterCalls = 0;
Object.defineProperty(objs[7], "x", {
	get() {
		getterCalls++;
		return 700 + getterCalls;
	},
	configurable: true,
});
assert.sameValue(readX(objs[7]), 701);
assert.sameValue(readX(objs[7]), 702);

// Move a property from own to its prototype.
const protoA = { x: 901 };
Object.setPrototypeOf(objs[9], protoA);
delete objs[9].x;
assert.sameValue(readX(objs[9]), 901);
assert.sameValue(readX(objs[9]), 901);

// Replace the prototype with one that has a different value.
const protoB = { x: 902 };
Object.setPrototypeOf(objs[9], protoB);
assert.sameValue(readX(objs[9]), 902);
assert.sameValue(readX(objs[9]), 902);

// Make a property non-writable and update its value via Object.defineProperty.
Object.defineProperty(objs[11], "x", { value: 1100, writable: false, configurable: true });
assert.sameValue(readX(objs[11]), 1100);
Object.defineProperty(objs[11], "x", { value: 1101, writable: false, configurable: true });
assert.sameValue(readX(objs[11]), 1101);

// Mix in a Proxy and primitives at the same megamorphic site.
let proxyCalls = 0;
const p = new Proxy({ x: 42 }, {
	get(target, prop, receiver) {
		proxyCalls++;
		return target[prop] + proxyCalls;
	},
});
assert.sameValue(readX(p), 43);
assert.sameValue(readX(p), 44);

Number.prototype.x = "num-x";
String.prototype.x = "str-x";
Boolean.prototype.x = "bool-x";
try {
	assert.sameValue(readX(123), "num-x");
	assert.sameValue(readX("abc"), "str-x");
	assert.sameValue(readX(true), "bool-x");
	// Verify remaining normal shapes still read accurately afterwards.
	for (let j = 0; j < objs.length; j++) {
		if (j === 5 || j === 7 || j === 9 || j === 11) {
			continue;
		}
		assert.sameValue(readX(objs[j]), j + 1);
	}
} finally {
	delete Number.prototype.x;
	delete String.prototype.x;
	delete Boolean.prototype.x;
}
