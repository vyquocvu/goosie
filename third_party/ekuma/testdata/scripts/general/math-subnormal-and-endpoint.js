// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Logarithms of subnormals and acos near the endpoints"
flags: [noStrict]
---*/

assert.sameValue(Math.abs(Math.log(Number.MIN_VALUE) - (-744.4400719213812)) <= 2 ** -43, true);
assert.sameValue(Math.abs(Math.log10(Number.MIN_VALUE) - (-323.3062153431158)) <= 2 ** -44, true);
const x = 1 - Number.EPSILON;
assert.sameValue(Math.abs(Math.acos(x) - 2.1073424255447017e-8) <= 2 ** -78, true);
assert.sameValue(Math.abs(Math.acos(-x) - 3.1415926325163688) <= 2 ** -51, true);
