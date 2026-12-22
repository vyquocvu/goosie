// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A lazy foreign Function prototype supplies Symbol.hasInstance"
flags: [noStrict]
---*/

const other = $262.createRealm();
const rhs = other.evalScript("() => {}");
Object.setPrototypeOf(Object.getPrototypeOf(rhs), Function.prototype);
try {
	({}) instanceof rhs;
	throw new Test262Error("expected a non-object prototype to throw");
} catch (e) {
	assert.sameValue(e.constructor, other.global.TypeError);
}
