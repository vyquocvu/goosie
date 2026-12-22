// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Strict stores of a product and of a sum of a product into elements store their values and throw a TypeError for a frozen array"
---*/

// OpMul / OpMulAdd + OpSetIndex fusion.
function mulStore(a, i, x, y, z) {
	"use strict";
	a[i] = x * y;
	a[i + 1] = x * y + z;
}
function testMulStore() {
	const f = [0.5, 0.5, 0.5];
	mulStore(f, 0, 2.5, 4, 1.25);
	const frozen = Object.freeze([0.5, 0.5]);
	let threw = false;
	try { mulStore(frozen, 0, 2, 3, 4); } catch (e) { threw = e instanceof TypeError; }
	assert.sameValue(f[0], 10, "the product");
	assert.sameValue(f[1], 11.25, "the sum of the product");
	assert.sameValue(threw, true, "a store into a frozen array");
}
testMulStore();
