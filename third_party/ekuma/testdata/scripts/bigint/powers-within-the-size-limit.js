// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Powers of two and four below the size limit of 2 ** 30 bits equal the shifts of one"
flags: [noStrict]
---*/

assert.sameValue(2n ** 40000000n === 1n << 40000000n, true, "2n ** 40000000n");
assert.sameValue(4n ** 20000000n === 1n << 40000000n, true, "4n ** 20000000n");
assert.sameValue((-2n) ** 33554433n === -(1n << 33554433n), true, "(-2n) ** 33554433n");
