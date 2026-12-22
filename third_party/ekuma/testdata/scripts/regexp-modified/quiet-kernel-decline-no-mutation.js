// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp quiet kernels that decline on >64 KiB output leave no partial lastIndex or legacy static mutations"
---*/

const pad = "x".repeat(200);
const subj = "ab".repeat(500); // 1000 bytes (<= 64 KiB), expanded output > 100 KiB (> 64 KiB)

// Global RegExp with $1/$& substitution exceeding 64 KiB.
for (let round = 0; round < 3; round++) {
	const re = /([a-z])/g;
	re.lastIndex = 7;
	const out = subj.replace(re, "$1" + pad + "$&");
	assert.sameValue(re.lastIndex, 0);
	assert.sameValue(out.length, 1000 * (2 + pad.length));
	assert.sameValue(out.startsWith("a" + pad + "ab" + pad + "b"), true);
	assert.sameValue(RegExp.$1, "b");
	assert.sameValue(RegExp.lastMatch, "b");
	assert.sameValue(RegExp.lastParen, "b");
	assert.sameValue(RegExp.leftContext, subj.slice(0, -1));
	assert.sameValue(RegExp.rightContext, "");
}

// Global + sticky (/gy) RegExp with $1 substitution exceeding 64 KiB.
for (let round = 0; round < 3; round++) {
	const re = /([a-z])/gy;
	re.lastIndex = 5;
	const out = subj.replace(re, "$1" + pad);
	assert.sameValue(re.lastIndex, 0);
	assert.sameValue(out.length, 1000 * (1 + pad.length));
	assert.sameValue(RegExp.$1, "b");
	assert.sameValue(RegExp.lastMatch, "b");
	assert.sameValue(RegExp.lastParen, "b");
}

// Discarded return value (q.discard = true) on >64 KiB substitution still commits exact statics and lastIndex.
for (let round = 0; round < 3; round++) {
	const re = /([a-z])/gy;
	re.lastIndex = 9;
	subj.replace(re, "$1" + pad);
	assert.sameValue(re.lastIndex, 0);
	assert.sameValue(RegExp.$1, "b");
	assert.sameValue(RegExp.lastMatch, "b");
	assert.sameValue(RegExp.lastParen, "b");
}

// Sticky non-global (/y) RegExp with replace preserves lastIndex progression and legacy statics.
for (let round = 0; round < 3; round++) {
	const re = /([a-z])/y;
	re.lastIndex = 2;
	const out = subj.replace(re, "$1" + pad);
	assert.sameValue(re.lastIndex, 3);
	assert.sameValue(out.length, subj.length + pad.length);
	assert.sameValue(RegExp.$1, "a");
	assert.sameValue(RegExp.lastMatch, "a");
	assert.sameValue(RegExp.leftContext, "ab");
}

// String.prototype.split with capturing groups on a large subject (>64 KiB output array).
for (let round = 0; round < 2; round++) {
	const splitSubj = "a,b,".repeat(5000);
	const re = /(,)/;
	const parts = splitSubj.split(re);
	assert.sameValue(parts.length, 20001);
	assert.sameValue(parts[0], "a");
	assert.sameValue(parts[1], ",");
	assert.sameValue(parts[2], "b");
	assert.sameValue(RegExp.$1, ",");
	assert.sameValue(RegExp.lastMatch, ",");
	assert.sameValue(RegExp.lastParen, ",");
}
