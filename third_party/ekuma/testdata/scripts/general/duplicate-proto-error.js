// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Duplicate __proto__ in an object literal reports a duplicate __proto__ SyntaxError"
flags: [noStrict]
---*/

let err;
try {
	eval("x = {'__proto__': 1, '__proto__': 1}");
} catch (e) {
	err = e;
}
assert.sameValue(err instanceof SyntaxError, true, "expected SyntaxError");
assert.sameValue(err.message.includes("__proto__"), true, "expected __proto__ in message, got: " + err.message);

// Destructuring pattern with duplicate __proto__ remains valid.
let a, b;
({ '__proto__': a, '__proto__': b } = { a: 1 });
assert.sameValue(a, Object.prototype);
assert.sameValue(b, Object.prototype);
