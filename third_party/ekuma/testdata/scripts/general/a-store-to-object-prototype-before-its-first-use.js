// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A store of a property to Object.prototype before its first use adds the property after the built-in ones"
---*/

const op = Reflect.getPrototypeOf({});
op.foo = 123;
assert.sameValue(op.foo, 123, "the property of Object.prototype");
assert.sameValue(({}).foo, 123, "the inherited property");
assert.sameValue(Object.hasOwn(op, "foo"), true, "Object.hasOwn");
assert.sameValue(Reflect.ownKeys(op).indexOf("foo") >= 12, true, "the position in Reflect.ownKeys");
