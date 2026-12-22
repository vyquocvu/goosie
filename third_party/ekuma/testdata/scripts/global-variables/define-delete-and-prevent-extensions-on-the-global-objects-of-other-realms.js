// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Stores, definitions, deletions, and preventExtensions on the global object of another realm apply to its built-in globals"
---*/

const g1 = $262.createRealm().global;
const g2 = $262.createRealm().global;

g1.Math = 42;
assert.sameValue(delete g1.Math, true, "the deletion of a stored Math");
assert.sameValue(Object.hasOwn(g1, "Math"), false, "the stored Math after the deletion");
assert.sameValue(typeof g1.Math, "undefined", "the type of the stored Math after the deletion");

Object.defineProperty(g2, "Math", { value: 42, writable: false, configurable: false });
Object.preventExtensions(g2);
assert.sameValue(g2.Math, 42, "a defined Math");
assert.sameValue(Object.getOwnPropertyDescriptor(g2, "Math").configurable, false, "the configurability of a defined Math");
