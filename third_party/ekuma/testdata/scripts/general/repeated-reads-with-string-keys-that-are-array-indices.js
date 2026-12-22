// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Repeated reads of an array with string keys that are array indices find the inherited element of a hole and an own element each time"
---*/

Array.prototype[1] = "p";
const a = [0, , 2];
const hole = "1", own = "2";
assert.sameValue(a[hole], "p", "the first read of a hole");
assert.sameValue(a[hole], "p", "the second read of a hole");
assert.sameValue(a[own], 2, "the first read of an element");
assert.sameValue(a[own], 2, "the second read of an element");
