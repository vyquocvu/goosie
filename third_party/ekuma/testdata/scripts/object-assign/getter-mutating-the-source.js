// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Object.assign skips the keys that a getter of the source deletes and adds"
flags: [noStrict]
---*/

const src = {a: 1, get b() { delete src.c; src.d = 4; return 2; }, c: 3};
const r = Object.assign({}, src);
const keys = Object.keys(r);
assert.sameValue(keys.length, 2);
assert.sameValue(keys[0], "a");
assert.sameValue(keys[1], "b");
assert.sameValue(r.a, 1);
assert.sameValue(r.b, 2);
