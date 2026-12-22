// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A strict masked store through a post-incremented index stores into arrays of every kind of elements and throws a TypeError for a frozen array"
---*/

// Post-increment masked store: w[j++] = x & mask.
function maskedStore(w, j, x) {
	"use strict";
	w[j++] = x & 0xff;
	return j;
}
function testMaskedStore() {
	const packedF = [0.5, 1.5, 2.5];
	const packedI = new Array(200).fill(0);
	const boxed = [{}, "a", true];
	const lit = () => [1, 2, 3];
	const j1 = maskedStore(packedF, 1, 0x123);
	const j2 = maskedStore(packedI, 10, 0x2ab);
	const j3 = maskedStore(boxed, 1, 0x3cd);
	const l = lit();
	const j4 = maskedStore(l, 0, 0x4ef);
	const fresh = lit();
	const frozen = Object.freeze([1, 2, 3]);
	let threw = false;
	try { maskedStore(frozen, 0, 5); } catch (e) { threw = e instanceof TypeError; }
	assert.sameValue(j1, 2, "the index after a store into fractional numbers");
	assert.sameValue(packedF[1], 35, "a store into fractional numbers");
	assert.sameValue(j2, 11, "the index after a store into integers");
	assert.sameValue(packedI[10], 171, "a store into integers");
	assert.sameValue(j3, 2, "the index after a store into other values");
	assert.sameValue(boxed[1], 205, "a store into other values");
	assert.sameValue(j4, 1, "the index after a store into an array of a literal");
	assert.sameValue(l[0], 239, "a store into an array of a literal");
	assert.sameValue(fresh[0], 1, "the next array of the literal");
	assert.sameValue(threw, true, "a store into a frozen array");
}
testMaskedStore();
