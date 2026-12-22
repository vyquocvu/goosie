// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A read of the global Object.prototype keeps the last of two stores to it before its first use"
---*/

const op = Reflect.getPrototypeOf({});
op.foo = 1;
op.foo = 2;
Object.prototype;
assert.sameValue(op.foo, 2);
