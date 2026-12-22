// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Deleting all secondary primitive entries from a WeakMap shrinks without panicking on later lookups or deletes"
---*/

const m1 = new WeakMap();
const m2 = new WeakMap();
const keys = [];
for (let i = 0; i < 100; i++) {
	const k = {};
	keys.push(k);
	m1.set(k, i);
	m2.set(k, i);
}
for (let i = 0; i < keys.length; i++) {
	assert.sameValue(m2.delete(keys[i]), true);
}
assert.sameValue(m2.get(keys[0]), undefined);
assert.sameValue(m2.has(keys[0]), false);
assert.sameValue(m2.delete(keys[0]), false);
m2.set(keys[0], 42);
assert.sameValue(m2.get(keys[0]), 42);
