// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Object.assign copies the properties of a source without a prototype into a target without a prototype"
---*/

const r = Object.assign(Object.create(null), {__proto__: null, x: 1, y: 2});
assert.sameValue(r.x, 1);
assert.sameValue(r.y, 2);
assert.sameValue(Object.getPrototypeOf(r), null);
