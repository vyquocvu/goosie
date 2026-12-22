// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "MakeDay carries the months beyond a year into the year with exact floor division, also where the quotient of floating-point division rounds"
---*/

assert.sameValue(new Date(Date.UTC(-4503599627370496, 54043195528445960, 1)).toISOString(), "0000-09-01T00:00:00.000Z");
assert.sameValue(new Date(Date.UTC(4503599627370496, -54043195528445960, 1)).toISOString(), "-000001-05-01T00:00:00.000Z");
assert.sameValue(new Date(Date.UTC(-384307168202282304, 2 ** 62, 1)).toISOString(), "0000-05-01T00:00:00.000Z");
