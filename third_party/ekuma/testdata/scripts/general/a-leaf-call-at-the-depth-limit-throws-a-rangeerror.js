// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A call of a function that calls nothing throws a RangeError at the depth limit"
---*/

function leaf() {
	return 1;
}
let leafErr = "";
function deep(n) {
	if (n === 0) return leaf();
	try {
		return deep(n - 1) + leaf();
	} catch (e) {
		leafErr = e.name;
		return 0;
	}
}
deep(100000);
assert.sameValue(leafErr, "RangeError");
