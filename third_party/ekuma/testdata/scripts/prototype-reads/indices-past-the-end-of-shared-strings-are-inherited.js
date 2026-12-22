// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An index past the end of a string that all VMs share is looked up on String.prototype and Object.prototype"
---*/

const stored = [];
Object.prototype[1] = "object";
Object.prototype[20] = "far";
String.prototype[2] = "string";
Object.defineProperty(String.prototype, 3, {
	set(v) { stored.push(v); },
	configurable: true,
});
try {
	assert.sameValue(""[0], undefined);
	assert.sameValue(""[1], "object");
	assert.sameValue(""[2], "string");
	assert.sameValue("a"[0], "a");
	assert.sameValue("a"[1], "object");
	assert.sameValue("a"[2], "string");
	assert.sameValue("constructor"[2], "n");
	assert.sameValue("constructor"[20], "far");
	for (let i = 1; i < 3; i++) {
		assert.sameValue("a"[i], i === 1 ? "object" : "string");
	}

	""[3] = 8;
	"a"[3] = 9;
	assert.sameValue(stored.join(), "8,9");
} finally {
	delete Object.prototype[1];
	delete Object.prototype[20];
	delete String.prototype[2];
	delete String.prototype[3];
}
