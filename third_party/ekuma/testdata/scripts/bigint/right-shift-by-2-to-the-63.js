// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A right shift by 2 ** 63, which overflows an int64, shifts out every bit"
---*/

assert.sameValue(123n >> (1n << 63n), 0n, "a positive value");
assert.sameValue((-5n) >> (1n << 63n), -1n, "a negative value");
