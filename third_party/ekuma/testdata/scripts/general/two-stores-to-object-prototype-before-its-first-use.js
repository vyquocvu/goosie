// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Two stores of a property to Object.prototype before its first use leave one property after the built-in ones"
---*/

const op = Reflect.getPrototypeOf({});
op.foo = 123;
op.foo = 456;
const keys = Reflect.ownKeys(op);
const forInKeys = [];
for (const k in {}) {
	forInKeys.push(k);
}
assert.sameValue(op.foo, 456, "the property of Object.prototype");
assert.sameValue(({}).foo, 456, "the inherited property");
assert.sameValue(Object.hasOwn(op, "foo"), true, "Object.hasOwn");
assert.sameValue(keys.indexOf("foo") >= 12, true, "the position in Reflect.ownKeys");
assert.sameValue(forInKeys.join(), "foo", "for-in");
