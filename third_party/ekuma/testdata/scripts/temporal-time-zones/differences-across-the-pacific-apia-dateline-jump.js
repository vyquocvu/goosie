// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Differences across the day that Pacific/Apia skipped to cross the date line"
---*/

const a1 = Temporal.ZonedDateTime.from("2011-12-31T12:00:00[Pacific/Apia]");
const a2 = Temporal.ZonedDateTime.from("2011-12-31T10:30:00[Pacific/Apia]");
assert.sameValue(a1.until(a2, { largestUnit: "day", smallestUnit: "hour" }).toString(), "-PT1H", "in hours");
const a3 = Temporal.ZonedDateTime.from("2012-01-01T12:00:00[Pacific/Apia]");
assert.sameValue(a3.until(a1, { largestUnit: "day", smallestUnit: "day" }).toString(), "-P1D", "in days");
