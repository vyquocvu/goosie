// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "a later source of Object.assign changes a target that took the shape of the first source, and leaves the first source alone"
flags: [noStrict]
---*/

const first = {a: 1, b: 2};
const r = Object.assign({}, first, {b: 3, c: 4});

const rKeys = Object.keys(r);
assert.sameValue(rKeys.length, 3);
assert.sameValue(rKeys[0], "a");
assert.sameValue(rKeys[1], "b");
assert.sameValue(rKeys[2], "c");
assert.sameValue(r.a, 1);
assert.sameValue(r.b, 3);
assert.sameValue(r.c, 4);

const firstKeys = Object.keys(first);
assert.sameValue(firstKeys.length, 2);
assert.sameValue(firstKeys[0], "a");
assert.sameValue(firstKeys[1], "b");
assert.sameValue(first.a, 1);
assert.sameValue(first.b, 2);
