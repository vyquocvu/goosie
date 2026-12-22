// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "replacing text between lone surrogates joins them into one code point"
---*/

var split = "\ud83dx\ude00";
var joined = "😀";
for (var i = 0; i < 3; i++) {
	assert.sameValue(split.replace("x", ""), joined);
	assert.sameValue(split.replace(/x/, ""), joined);
	assert.sameValue(split.replace(/x/g, ""), joined);
	assert.sameValue("\ud83dx".replace("x", "\ude00"), joined);
	assert.sameValue("\ud83dx".replace(/x/, "\ude00"), joined);
	assert.sameValue(split.replace(/x/, "").codePointAt(0), 0x1f600);
}
