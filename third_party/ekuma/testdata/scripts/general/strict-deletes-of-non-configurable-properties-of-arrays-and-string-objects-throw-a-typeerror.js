// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Strict deletes of the length of arrays and of the indices and length of a String object throw a TypeError after a concatenation"
---*/

function strictProp(o, x, y) { "use strict"; let s = x + y; return delete o.length; }
function strictKey(o, k, x, y) { "use strict"; let s = x + y; return delete o[k]; }
function throwsTypeError(fn) {
	try { fn(); return "no-throw"; }
	catch (e) { return e.name; }
}

const arr = [1, 2];
const str = new String("abc");
str[3] = "extra";
assert.sameValue(throwsTypeError(() => strictProp(arr, "a", "b")), "TypeError", "the length of an array");
assert.sameValue(throwsTypeError(() => strictKey(arr, "length", "a", "b")), "TypeError", "the length of an array with a computed key");
assert.sameValue(throwsTypeError(() => strictProp(Array.prototype, "a", "b")), "TypeError", "the length of Array.prototype");
assert.sameValue(throwsTypeError(() => strictKey(str, 0, "a", "b")), "TypeError", "index 0 of a String object");
assert.sameValue(throwsTypeError(() => strictKey(str, 2, "a", "b")), "TypeError", "index 2 of a String object");
assert.sameValue(throwsTypeError(() => strictProp(str, "a", "b")), "TypeError", "the length of a String object");
