// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "JSON.stringify writes an object shared by every level of a chain 160 levels deep each time, and throws a TypeError once the chain ends in a cycle"
---*/

const shared = {v: 1};
const root = {a: shared, b: shared};
let cur = root;
for (let i = 0; i < 160; i++) {
	cur.next = {i, shared};
	cur = cur.next;
}
const json = JSON.stringify(root);
assert.sameValue(json.length, 5355);
assert.sameValue(json.startsWith('{"a":{"v":1},"b":{"v":1},"next":{"i":0,"shared":{"v":1},"next":{"i":1,'), true);
assert.sameValue(json.endsWith('{"i":159,"shared":{"v":1}}' + "}".repeat(160)), true);

cur.cycle = root;
let error;
try {
	JSON.stringify(root);
} catch (e) {
	error = e;
}
assert.sameValue(error.constructor, TypeError);
