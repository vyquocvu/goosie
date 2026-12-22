// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Left-nested addition chains read each term when they reach it, concatenate from the first string on, and convert objects in order"
---*/

// Left-nested addition chains with side effects, strings, and aliasing.
function addChainSideEffect() {
	let x = 1;
	const r1 = x + (x = 10, 2) + 3 + x; // 1 + 2 + 3 + 10 = 16
	let a = 2;
	a = a + 3 + 4 + 5; // 14
	const s = 1 + 2 + "x" + 4 + 5; // "3x45"
	let order = "";
	const mk = (tag, v) => ({ valueOf() { order += tag; return v; } });
	const r2 = mk("a", 1) + mk("b", 2) + mk("c", 3) + mk("d", 4);
	assert.sameValue(r1, 16, "a chain with an assignment to a term");
	assert.sameValue(a, 14, "a chain assigned to its first term");
	assert.sameValue(s, "3x45", "a chain with a string");
	assert.sameValue(r2, 10, "a chain of objects");
	assert.sameValue(order, "abcd", "the order of the conversions");
}
addChainSideEffect();
