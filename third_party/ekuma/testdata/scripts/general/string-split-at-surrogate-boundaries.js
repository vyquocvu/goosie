// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "string split at surrogate boundaries"
flags: [noStrict]
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (var i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

assertArray("😀".split("\ud83d"), ["", "\ude00"]);
assertArray("😀".split("\ude00"), ["\ud83d", ""]);
assertArray("😀x😀".split("\ude00x\ud83d"), ["\ud83d", "\ude00"]);
assertArray("😀😀".split("\ud83d", 2), ["", "\ude00"]);
