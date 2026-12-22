// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Duration.total, Duration.round, and ZonedDateTime differences across Pacific/Apia 2011-12-30 skipped day"
---*/

function assertThrowsRange(fn, label) {
  let threw = false;
  try {
    fn();
  } catch (e) {
    threw = e instanceof RangeError;
  }
  assert.sameValue(threw, true, label);
}

const afterSkip = Temporal.ZonedDateTime.from("2011-12-31T12:00:00+14:00[Pacific/Apia]");
const negHour = Temporal.Duration.from({ hours: -1 });

// Negative sub-day duration from 2011-12-31 hits the zero-length skipped day 2011-12-30.
assertThrowsRange(() => negHour.total({ unit: "day", relativeTo: afterSkip }), "total day -1h from 2011-12-31");
assertThrowsRange(() => negHour.round({ smallestUnit: "day", relativeTo: afterSkip, roundingMode: "trunc" }), "round day -1h from 2011-12-31");
assertThrowsRange(() => afterSkip.until(afterSkip.subtract({ hours: 1 }), { largestUnit: "day", smallestUnit: "day" }), "until day -1h from 2011-12-31");
assertThrowsRange(() => afterSkip.since(afterSkip.subtract({ hours: 1 }), { largestUnit: "day", smallestUnit: "day" }), "since day -1h from 2011-12-31");

// Week window from 2011-12-31 spans 6 real days (144 hours) to 2011-12-24 and remains well-defined.
assert.sameValue(negHour.total({ unit: "week", relativeTo: afterSkip }), -1 / 144, "total week -1h from 2011-12-31");
assert.sameValue(negHour.round({ smallestUnit: "week", relativeTo: afterSkip, roundingMode: "trunc" }).toString(), "PT0S", "round week -1h trunc");

// Positive durations from 2011-12-29 cross the skipped day: +24h reaches 2011-12-31 (P2D),
// and +25h reaches 2011-12-31T13:00 (P2DT1H), whose [2, 3] day window is a normal 24h day.
const beforeSkip = Temporal.ZonedDateTime.from("2011-12-29T12:00:00-10:00[Pacific/Apia]");
assert.sameValue(Temporal.Duration.from({ hours: 1 }).total({ unit: "day", relativeTo: beforeSkip }), 1 / 24, "total day +1h from 2011-12-29");
assert.sameValue(Temporal.Duration.from({ hours: 1 }).total({ unit: "week", relativeTo: beforeSkip }), 1 / 144, "total week +1h from 2011-12-29");
assert.sameValue(Temporal.Duration.from({ hours: 25 }).total({ unit: "day", relativeTo: beforeSkip }), 2 + 1 / 24, "total day +25h from 2011-12-29");
assert.sameValue(Temporal.Duration.from({ hours: 25 }).round({ smallestUnit: "day", relativeTo: beforeSkip, roundingMode: "trunc" }).toString(), "P2D", "round day +25h from 2011-12-29");
assert.sameValue(beforeSkip.until(beforeSkip.add({ hours: 25 }), { largestUnit: "day", smallestUnit: "day" }).toString(), "P2D", "until day +25h from 2011-12-29");
