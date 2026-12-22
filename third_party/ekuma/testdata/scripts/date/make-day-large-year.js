// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "MakeDay accepts years beyond +-1,000,000 when a finite time value exists for the normalized year and month"
---*/

// Fast path (|ym| <= 1e12) beyond +-1,000,000 brought back into TimeClip range via date.
assert.sameValue(Date.UTC(1000000, 12, -364523337), 0);
assert.sameValue(Date.UTC(1000001, 0, -364523337), 0);
assert.sameValue(Date.UTC(-1000001, 0, 365962394), 0);
assert.sameValue(Date.UTC(1e12, 0, -365242499280471), 0);

// Cold path (|ym| > 1e12) where a finite integral time value exists.
assert.sameValue(Date.UTC(1e13, 0, -3652424999280471), 0);
assert.sameValue(Date.UTC(-1e13, 0, 3652425000719529), 0);

// Out-of-range years where no finite time value exists in Step 8 return NaN.
assert.sameValue(Date.UTC(1e308, 0, -1e308), NaN);
assert.sameValue(Date.UTC(-1e308, 0, 1e308), NaN);

// At |ym| = 1e20, 1 ULP of TimeFromYear(ym) exceeds a full year, so TimeFromYear(ym) == TimeFromYear(ym + 1)
// and no finite time value satisfies YearFromTime(tv) == ym.
assert.sameValue(Date.UTC(1e20, 0, -36524250000000000000000), NaN);
assert.sameValue(Date.UTC(-1e20, 0, 36524250000000000000000), NaN);
