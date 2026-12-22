// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A WeakMap entry keeps its value through replacements, a key that another weak collection drops, and deletions, and the other entries stay"
---*/

const map = new WeakMap();
const keys = Array.from({ length: 40 }, () => ({}));
const anchor = new WeakSet(keys);
keys.forEach((key, i) => map.set(key, i));
const key = keys[0], value = {};
const child = Object.create(key);
map.set(key, value);
assert.sameValue(map.get(key), value, "a replaced value");
map.set(key, undefined);
assert.sameValue(map.has(key), true, "the entry of a stored undefined");
assert.sameValue(map.get(key), undefined, "a stored undefined");
const minBigInt = -(1n << 63n);
map.set(key, minBigInt);
assert.sameValue(map.get(key), minBigInt, "a stored BigInt");
anchor.delete(key);
map.set(key, 42n);
assert.sameValue(map.get(key), 42n, "a value stored after the WeakSet deleted the key");
assert.sameValue(Object.getPrototypeOf(child), key, "the key as a prototype");
assert.sameValue(map.delete(key), true, "a deletion");
assert.sameValue(map.has(key), false, "the entry after a deletion");
map.set(keys[1], {});
assert.sameValue(map.delete(keys[1]), true, "the deletion of an object value");
assert.sameValue(map.has(keys[1]), false, "the entry after the deletion of an object value");
for (let i = 2; i < keys.length; i++) {
	assert.sameValue(map.get(keys[i]), i, "another entry");
}
map.set(keys[1], -1);
assert.sameValue(map.get(keys[1]), -1, "a reinserted entry");
