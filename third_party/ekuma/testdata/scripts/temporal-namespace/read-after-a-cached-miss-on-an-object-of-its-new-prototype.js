// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A cached miss on an object of a prototype does not hide a lazy property of Temporal given that prototype"
---*/

const p = {};
function instant(object) {
	return object.Instant;
}
Object.setPrototypeOf(Temporal, p);
instant(Object.create(p));
assert.sameValue(typeof instant(Temporal), "function");
