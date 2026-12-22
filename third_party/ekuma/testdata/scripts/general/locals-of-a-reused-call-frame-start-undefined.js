// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A call after a call that filled its frame with values sees undefined for its missing parameters and uninitialized variables"
---*/

function dirtyFrame(a, b) {
	var n0 = 1.5;
	var n1 = 42;
	var n2 = -0;
	var s0 = "hello";
	var o0 = {x: a + b};
	var b0 = true;
	var u0 = undefined;
	return n0 + n1 + n2 + o0.x + (b0 ? 1 : 0) + (u0 === undefined ? 0 : 1) + s0.length;
}
function cleanCheck(p0, p1, p2) {
	var v0, v1, v2, v3, v4, v5;
	assert.sameValue(p1, undefined);
	assert.sameValue(p2, undefined);
	assert.sameValue(v0, undefined);
	assert.sameValue(v1, undefined);
	assert.sameValue(v2, undefined);
	assert.sameValue(v3, undefined);
	assert.sameValue(v4, undefined);
	assert.sameValue(v5, undefined);
	assert.sameValue(typeof v0, "undefined");
	assert.sameValue(typeof v1, "undefined");
	return p0;
}
for (var i = 0; i < 50; i++) {
	dirtyFrame(i, i + 1);
	assert.sameValue(cleanCheck(i), i);
}
