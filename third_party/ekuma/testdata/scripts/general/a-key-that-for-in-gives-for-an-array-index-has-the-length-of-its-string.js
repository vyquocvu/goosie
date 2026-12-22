// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A key that for-in gives for an array index has the length of its string after a read of the array with it"
---*/

const a = [];
a[1234] = 0;
let n;
for (const k in a) {
	a[k];
	n = k.length;
}
assert.sameValue(n, 4, "the length of the key");
