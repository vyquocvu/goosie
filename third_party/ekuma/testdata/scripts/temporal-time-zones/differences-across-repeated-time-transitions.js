// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "ZonedDateTime differences, Duration.round, and Duration.total across fallback and repeated wall-clock transitions"
---*/

const calendarUnits = ["day", "week", "month", "year"];

function checkDifference(label, startStr, endStr, expectedUntil, expectedSince) {
  const start = Temporal.ZonedDateTime.from(startStr);
  const end = Temporal.ZonedDateTime.from(endStr);
  for (const largestUnit of calendarUnits) {
    const until = start.until(end, { largestUnit });
    assert.sameValue(until.toString(), expectedUntil, `${label} until (${largestUnit})`);
    assert.sameValue(start.add(until).equals(end), true, `${label} until round-trip (${largestUnit})`);

    const since = start.since(end, { largestUnit });
    assert.sameValue(since.toString(), expectedSince, `${label} since (${largestUnit})`);
  }
}

// 1. Midnight-crossing opposite-date fallback transitions (#3311).
const stJohns1 = "2010-11-07T00:00:59.999999999-02:30[America/St_Johns]";
const stJohns2 = "2010-11-06T23:01:00-03:30[America/St_Johns]";
checkDifference("America/St_Johns +1ns", stJohns1, stJohns2, "PT0.000000001S", "-PT0.000000001S");
checkDifference("America/St_Johns -1ns", stJohns2, stJohns1, "-PT0.000000001S", "PT0.000000001S");

const sj1 = Temporal.ZonedDateTime.from(stJohns1);
const sj2 = Temporal.ZonedDateTime.from(stJohns2);
assert.sameValue(sj1.until(sj2, { largestUnit: "day", smallestUnit: "day" }).toString(), "PT0S", "St_Johns until smallestUnit day");
assert.sameValue(sj2.until(sj1, { largestUnit: "day", smallestUnit: "day" }).toString(), "PT0S", "St_Johns reverse until smallestUnit day");
assert.sameValue(sj2.since(sj1, { largestUnit: "day", smallestUnit: "day" }).toString(), "PT0S", "St_Johns since smallestUnit day");
assert.sameValue(
  Temporal.Duration.from({ nanoseconds: 1 }).round({ largestUnit: "day", relativeTo: sj1 }).toString(),
  "PT0.000000001S",
  "St_Johns Duration.round +1ns",
);
assert.sameValue(
  Temporal.Duration.from({ nanoseconds: 1 }).round({ largestUnit: "day", smallestUnit: "day", relativeTo: sj1 }).toString(),
  "PT0S",
  "St_Johns Duration.round +1ns smallestUnit day",
);
assert.sameValue(
  Temporal.Duration.from({ nanoseconds: -1 }).round({ largestUnit: "day", relativeTo: sj2 }).toString(),
  "-PT0.000000001S",
  "St_Johns Duration.round -1ns",
);
assert.sameValue(
  Temporal.Duration.from({ nanoseconds: 1 }).total({ unit: "day", relativeTo: sj1 }),
  1 / 90000e9,
  "St_Johns Duration.total +1ns",
);

const casey1 = "2010-03-05T01:00:00+11:00[Antarctica/Casey]";
const casey2 = "2010-03-04T23:00:00+08:00[Antarctica/Casey]";
checkDifference("Antarctica/Casey +1h", casey1, casey2, "PT1H", "-PT1H");
checkDifference("Antarctica/Casey -1h", casey2, casey1, "-PT1H", "PT1H");
assert.sameValue(
  Temporal.Duration.from({ hours: 1 }).round({ largestUnit: "day", relativeTo: Temporal.ZonedDateTime.from(casey1) }).toString(),
  "PT1H",
  "Casey Duration.round +1h",
);
assert.sameValue(
  Temporal.Duration.from({ hours: 1 }).total({ unit: "day", relativeTo: Temporal.ZonedDateTime.from(casey1) }),
  1 / 27,
  "Casey Duration.total +1h",
);

const adak1 = "1867-10-19T00:00:00+12:13[America/Adak]";
const adak2 = "1867-10-18T12:44:35.000000001-11:47[America/Adak]";
checkDifference("America/Adak opposite-date forward", adak1, adak2, "PT12H44M35.000000001S", "-PT12H44M35.000000001S");
checkDifference("America/Adak opposite-date backward", adak2, adak1, "-PT12H44M35.000000001S", "PT12H44M35.000000001S");

// 2. intermediate.Date == start.Date when ns1 is in the second pass of a repeated hour (#3345).
const caseyRepeat1 = "2010-03-05T00:00:00+08:00[Antarctica/Casey]";
const caseyRepeat2 = "2010-03-04T23:00:00+08:00[Antarctica/Casey]";
checkDifference("Antarctica/Casey second pass -1h", caseyRepeat1, caseyRepeat2, "-PT1H", "PT1H");
checkDifference("Antarctica/Casey second pass +1h", caseyRepeat2, caseyRepeat1, "PT1H", "-PT1H");
assert.sameValue(
  Temporal.Duration.from({ hours: -1 }).round({ largestUnit: "day", relativeTo: Temporal.ZonedDateTime.from(caseyRepeat1) }).toString(),
  "-PT1H",
  "Casey second pass Duration.round -1h",
);

checkDifference(
  "America/New_York 2010 second pass -24h",
  "2010-11-07T01:00:00-05:00[America/New_York]",
  "2010-11-06T02:00:00-04:00[America/New_York]",
  "-PT24H",
  "PT24H",
);
checkDifference(
  "America/New_York 2025 second pass +23h",
  "2025-11-02T01:30:00-05:00[America/New_York]",
  "2025-11-03T00:30:00-05:00[America/New_York]",
  "PT23H",
  "-PT23H",
);
checkDifference(
  "America/New_York 2025 second pass +23h59m59s",
  "2025-11-02T01:30:00-05:00[America/New_York]",
  "2025-11-03T01:29:59-05:00[America/New_York]",
  "PT23H59M59S",
  "-PT23H59M59S",
);
checkDifference(
  "America/St_Johns second pass +1h",
  "2010-11-06T23:01:00-03:30[America/St_Johns]",
  "2010-11-07T00:01:00-03:30[America/St_Johns]",
  "PT1H",
  "-PT1H",
);
const phoenix1 = "1944-10-01T00:00:59-07:00[America/Phoenix]";
const phoenix2 = "1944-09-30T23:45:59-07:00[America/Phoenix]";
checkDifference("America/Phoenix second pass -15m", phoenix1, phoenix2, "-PT15M", "PT15M");
checkDifference("America/Phoenix second pass +15m", phoenix2, phoenix1, "PT15M", "-PT15M");

// 3. Backward 2-day difference across repeated midnight (#3347).
checkDifference(
  "America/Phoenix backward 2-day",
  "1944-10-02T00:00:59-07:00[America/Phoenix]",
  "1944-09-30T23:45:59-07:00[America/Phoenix]",
  "-PT24H15M",
  "PT24H15M",
);
checkDifference(
  "America/Adak backward 2-day",
  "1867-10-20T00:44:35-11:47[America/Adak]",
  "1867-10-18T12:44:35-11:47[America/Adak]",
  "-PT36H",
  "PT36H",
);
