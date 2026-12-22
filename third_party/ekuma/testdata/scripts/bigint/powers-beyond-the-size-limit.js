// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A power with more than 2 ** 30 bits throws a RangeError"
flags: [noStrict]
---*/

var results = [];
for (var f of [() => 2n ** (2n ** 30n), () => 3n ** 700000000n, () => (2n ** 64n + 1n) ** 20000000n, () => 2n ** (2n ** 64n)]) {
	try {
		f();
		results.push("no error");
	} catch (e) {
		results.push(e instanceof RangeError);
	}
}
assert.sameValue(results.join(), "true,true,true,true");
