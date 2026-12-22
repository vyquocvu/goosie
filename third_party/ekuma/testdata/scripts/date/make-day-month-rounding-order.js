// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "MakeDay rounds floor(month / 12) to IEEE-754 float64 before adding to year"
---*/

// |m| < 2^62 with |floor(m / 12)| > 2^53 (positive and negative month).
assert.sameValue(Date.UTC(-24019198012640624, 2 ** 58, 1), 1588291200000);
assert.sameValue(new Date(Date.UTC(-24019198012640624, 2 ** 58, 1)).toISOString(), "2020-05-01T00:00:00.000Z");

assert.sameValue(Date.UTC(24019198012644664, -(2 ** 58), 1), 1472688000000);
assert.sameValue(new Date(Date.UTC(24019198012644664, -(2 ** 58), 1)).toISOString(), "2016-09-01T00:00:00.000Z");

// |m| >= 2^62 (positive and negative month).
assert.sameValue(Date.UTC(-768614336404562560, 2 ** 63, 1), 2482531200000);
assert.sameValue(new Date(Date.UTC(-768614336404562560, 2 ** 63, 1)).toISOString(), "2048-09-01T00:00:00.000Z");

assert.sameValue(Date.UTC(768614336404566656, -(2 ** 63), 1), 2471904000000);
assert.sameValue(new Date(Date.UTC(768614336404566656, -(2 ** 63), 1)).toISOString(), "2048-05-01T00:00:00.000Z");

// new Date(year, month, date) uses MakeDay with the same rounding order.
const local = new Date(-24019198012640624, 2 ** 58, 1);
assert.sameValue(local.getFullYear(), 2020);
assert.sameValue(local.getMonth(), 4);
assert.sameValue(local.getDate(), 1);

// setUTCFullYear uses MakeDay with the same rounding order.
const d1 = new Date(0);
assert.sameValue(d1.setUTCFullYear(-24019198012640624, 2 ** 58, 1), 1588291200000);
assert.sameValue(d1.toISOString(), "2020-05-01T00:00:00.000Z");

// setUTCMonth carries large months with exact floor division before IEEE-754 addition.
const d2 = new Date(Date.UTC(1970, 0, 1));
assert.sameValue(d2.setUTCMonth(12 * 1000000, -365242499), 0);
assert.sameValue(d2.toISOString(), "1970-01-01T00:00:00.000Z");

// Non-finite balanced year returns NaN.
assert.sameValue(Date.UTC(Number.MAX_VALUE, Number.MAX_VALUE, 1), NaN);
assert.sameValue(Date.UTC(-Number.MAX_VALUE, -Number.MAX_VALUE, 1), NaN);
