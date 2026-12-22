// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "for-in, Object.keys, and JSON.stringify enumerate the global object in property order, and an own built-in global hides an inherited property"
---*/

Object.prototype.WeakSet = 123;
const leaked = [];
for (const k in globalThis) {
	if (k === "WeakSet") {
		leaked.push(k);
	}
}
assert.sameValue(Object.hasOwn(globalThis, "WeakSet"), true, "the own WeakSet");
assert.sameValue(leaked.length, 0, "the inherited WeakSet in for-in");

globalThis.aaaCustom = 1;
Object.defineProperty(globalThis, "Set", { enumerable: true, value: 99 });
assert.sameValue(Object.keys(globalThis).filter(k => k === "Set" || k === "aaaCustom").join(), "Set,aaaCustom", "Object.keys");
const forInOrder = [];
for (const k in globalThis) {
	if (k === "Set" || k === "aaaCustom") {
		forInOrder.push(k);
	}
}
assert.sameValue(forInOrder.join(), "Set,aaaCustom", "for-in");
// $262 refers to the global object.
const json = JSON.stringify(globalThis, (k, v) => k === "$262" ? undefined : v);
assert.sameValue(json.indexOf('"Set"') < json.indexOf('"aaaCustom"'), true, "JSON.stringify");
