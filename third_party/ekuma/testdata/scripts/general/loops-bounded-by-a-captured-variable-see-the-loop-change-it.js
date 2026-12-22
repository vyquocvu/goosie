// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Loops bounded by a variable of an outer function see a store to it in the loop body"
---*/

function makeLoop(limit) {
	return function() {
		var s = 0;
		for (var i = 1; i <= limit; i++) {
			s += i;
			if (i === 3) limit = 5;
		}
		for (var j = 0; j < limit; j++) {
			s += j;
		}
		return s;
	};
}
assert.sameValue(makeLoop(10)(), 25);
