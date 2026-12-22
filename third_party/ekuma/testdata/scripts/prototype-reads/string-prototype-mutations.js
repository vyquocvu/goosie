// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Primitive string reads see changes to String.prototype before any string is boxed"
---*/

function read(s) {
	return s.extra;
}

String.prototype.extra = 1;
assert.sameValue(read("a"), 1);
Object.defineProperty(String.prototype, "extra", {
	configurable: true,
	get() { return 2; }
});
assert.sameValue(read("b"), 2);
delete String.prototype.extra;
assert.sameValue(read("c"), undefined);
