// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An element read from a fractional array into a variable and added to itself"
---*/

function selfAdd(a, i) {
	var x = a[i];
	return x + x;
}
assert.sameValue(selfAdd([1.25, 2.5], 1), 5);
