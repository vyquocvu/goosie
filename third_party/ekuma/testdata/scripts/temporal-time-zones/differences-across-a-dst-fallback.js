// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Differences in days across the end of daylight saving time count the repeated hour"
---*/

const ny1 = Temporal.ZonedDateTime.from("2020-10-31T01:45:00-04:00[America/New_York]");
const ny2 = Temporal.ZonedDateTime.from("2020-11-01T01:30:00-05:00[America/New_York]");
assert.sameValue(ny1.until(ny2, { largestUnit: "day", smallestUnit: "day", roundingMode: "trunc" }).toString(), "P1D", "trunc");
assert.sameValue(ny1.until(ny2, { largestUnit: "day", smallestUnit: "day", roundingMode: "ceil" }).toString(), "P2D", "ceil");
assert.sameValue(Temporal.Duration.from({ hours: 24, minutes: 45 }).total({ unit: "days", relativeTo: ny1 }), 1.03, "total");
