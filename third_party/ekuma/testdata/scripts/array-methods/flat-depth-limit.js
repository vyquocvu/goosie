// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.flat throws RangeError when nesting exceeds the stack depth limit"
flags: [noStrict]
---*/

var a = [1];
a.push(a);

var threw = false;
try {
	a.flat(3001);
} catch (e) {
	threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
assert.sameValue(a.flat(10).length, 12);
