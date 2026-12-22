// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "String exotic [[DefineOwnProperty]] does not duplicate character index keys"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

// 1. freeze / seal / compatible defineProperty do not duplicate character indices.
const s = Object.freeze(new String("abc"));
assertArray(Reflect.ownKeys(s), ["0", "1", "2", "length"]);

const sDef = new String("xy");
Object.defineProperty(sDef, "0", { value: "x", writable: false, enumerable: true, configurable: false });
assertArray(Reflect.ownKeys(sDef), ["0", "1", "length"]);

// Incompatible redefinition on a character index throws TypeError.
for (const desc of [
	{ value: "z" },
	{ writable: true },
	{ configurable: true },
	{ enumerable: false },
	{ get() { return "x"; } },
]) {
	let err = "";
	try {
		Object.defineProperty(sDef, "0", desc);
	} catch (e) {
		err = e.name;
	}
	assert.sameValue(err, "TypeError");
}

// Out-of-bounds index still defines an ordinary property.
Object.defineProperty(sDef, "2", { value: "z", writable: true, enumerable: true, configurable: true });
assertArray(Reflect.ownKeys(sDef), ["0", "1", "2", "length"]);
assert.sameValue(sDef[2], "z");

// 2. Spreading or Object.assign from a frozen String object leaves no ghost properties.
const o = { ...s };
o[0] = "Z";
delete o[0];
assert.sameValue(o[0], undefined);
assert.sameValue(0 in o, false);
assertArray(Object.keys(o), ["1", "2"]);
assert.sameValue(o[1], "b");
assert.sameValue(o[2], "c");

const o2 = Object.assign({}, s);
delete o2[1];
assert.sameValue(1 in o2, false);
assertArray(Object.keys(o2), ["0", "2"]);
assert.sameValue(o2[0], "a");
assert.sameValue(o2[2], "c");

// 3. Proxy ownKeys invariant check passes on a sealed String exotic object.
const s2 = Object.seal(new String("abc"));
const p = new Proxy(s2, { ownKeys() { return ["0", "1", "2", "length"]; } });
assertArray(Reflect.ownKeys(p), ["0", "1", "2", "length"]);
