// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Sloppy deletes of the length of arrays and of the indices and length of a String object return false after a concatenation, and one of another index of the String object deletes it"
flags: [noStrict]
---*/

function sloppyProp(o, x, y) { let s = x + y; return delete o.length; }
function sloppyKey(o, k, x, y) { let s = x + y; return delete o[k]; }

const arr = [1, 2];
const str = new String("abc");
str[3] = "extra";
assert.sameValue(sloppyProp(arr, "a", "b"), false, "the length of an array");
assert.sameValue(sloppyKey(arr, "length", "a", "b"), false, "the length of an array with a computed key");
assert.sameValue(sloppyProp(Array.prototype, "a", "b"), false, "the length of Array.prototype");
assert.sameValue(arr.length, 2, "the length after the deletes");
assert.sameValue(sloppyKey(str, 0, "a", "b"), false, "index 0 of a String object");
assert.sameValue(sloppyKey(str, -0, "a", "b"), false, "index -0 of a String object");
assert.sameValue(sloppyProp(str, "a", "b"), false, "the length of a String object");
assert.sameValue(sloppyKey(str, 3, "a", "b"), true, "an index past the string");
assert.sameValue(str[3], undefined, "the deleted index");
