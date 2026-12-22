// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Repeated stores to an array with string keys that are array indices call the inherited setter of a hole and replace an own element each time"
flags: [noRepeat]
noRepeatReason: "it leaves a non-configurable setter on Array.prototype"
---*/

let log = "";
Object.defineProperty(Array.prototype, "1", {set(v) { log += v; }});
const a = [0, , 2];
const hole = "1", own = "2";
a[hole] = "x";
a[hole] = "y";
a[own] = "z";
a[own] = "w";
assert.sameValue(log, "xy", "the setter called by the stores to a hole");
assert.sameValue(Object.hasOwn(a, 1), false, "the hole");
assert.sameValue(a[2], "w", "the element");
