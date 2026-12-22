// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A cached number toString call observes method replacement and explicit radices"
---*/

// Math.sin enters the quiet interpreter before each method lookup.
function render(n) {
	Math.sin(0);
	return n.toString();
}
function hex(n) {
	Math.sin(0);
	return n.toString(16);
}

const original = Number.prototype.toString;
try {
	assert.sameValue(render(42), "42");
	assert.sameValue(render(12), "12");
	Number.prototype.toString = Number.prototype.valueOf;
	assert.sameValue(render(42), 42);
} finally {
	Number.prototype.toString = original;
}
assert.sameValue(hex(42), "2a");
assert.sameValue(hex(255), "ff");
