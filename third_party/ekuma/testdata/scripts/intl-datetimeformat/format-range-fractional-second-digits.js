// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Intl.DateTimeFormat formatRange and formatRangeToParts collapse ranges when truncated fractionalSecondDigits match"
---*/

function makeFormatter(fractionalSecondDigits) {
  const opts = {
    timeZone: "UTC",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  };
  if (fractionalSecondDigits !== undefined) {
    opts.fractionalSecondDigits = fractionalSecondDigits;
  }
  return new Intl.DateTimeFormat("en", opts);
}

function allShared(parts) {
  return parts.length > 0 && parts.every((p) => p.source === "shared");
}

function hasStartAndEnd(parts) {
  return parts.some((p) => p.source === "startRange") && parts.some((p) => p.source === "endRange");
}

// fractionalSecondDigits: 1 (100ms buckets)
{
  const dtf = makeFormatter(1);
  // 10ms vs 20ms -> both truncate to .0 -> collapsed
  assert.sameValue(dtf.formatRange(10, 20), "00:00:00.0", "fsd=1 sub-100ms collapsed");
  assert.sameValue(allShared(dtf.formatRangeToParts(10, 20)), true, "fsd=1 sub-100ms parts all shared");
  // 0ms vs 99ms -> both truncate to .0 -> collapsed
  assert.sameValue(dtf.formatRange(0, 99), "00:00:00.0", "fsd=1 0..99 collapsed");
  // 10ms vs 110ms -> .0 vs .1 -> range
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(10, 110)), true, "fsd=1 >=100ms is range");
  assert.sameValue(dtf.formatRange(10, 110).includes("00:00:00.0") && dtf.formatRange(10, 110).includes("00:00:00.1"), true, "fsd=1 range text");

  // Negative pre-1970 timestamps: -990ms is 23:59:59.010, -910ms is 23:59:59.090 (both .0).
  assert.sameValue(dtf.formatRange(-990, -910), "23:59:59.0", "fsd=1 pre-1970 collapsed");
  assert.sameValue(allShared(dtf.formatRangeToParts(-990, -910)), true, "fsd=1 pre-1970 parts shared");
  // -990ms (.010) vs -890ms (.110) -> .0 vs .1 -> range
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(-990, -890)), true, "fsd=1 pre-1970 range");
}

// fractionalSecondDigits: 2 (10ms buckets)
{
  const dtf = makeFormatter(2);
  // 10ms vs 19ms -> both truncate to .01 -> collapsed
  assert.sameValue(dtf.formatRange(10, 19), "00:00:00.01", "fsd=2 sub-10ms collapsed");
  assert.sameValue(allShared(dtf.formatRangeToParts(10, 19)), true, "fsd=2 sub-10ms parts all shared");
  // 10ms vs 20ms -> .01 vs .02 -> range
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(10, 20)), true, "fsd=2 >=10ms is range");

  // Negative pre-1970 timestamps: -990ms (.010) vs -981ms (.019) -> both .01 -> collapsed
  assert.sameValue(dtf.formatRange(-990, -981), "23:59:59.01", "fsd=2 pre-1970 collapsed");
  assert.sameValue(allShared(dtf.formatRangeToParts(-990, -981)), true, "fsd=2 pre-1970 parts shared");
  // -990ms (.010) vs -980ms (.020) -> range
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(-990, -980)), true, "fsd=2 pre-1970 range");
}

// fractionalSecondDigits: 3 (1ms buckets)
{
  const dtf = makeFormatter(3);
  assert.sameValue(dtf.formatRange(10, 10), "00:00:00.010", "fsd=3 identical collapsed");
  assert.sameValue(allShared(dtf.formatRangeToParts(10, 10)), true, "fsd=3 identical parts shared");
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(10, 11)), true, "fsd=3 1ms diff is range");
  assert.sameValue(hasStartAndEnd(dtf.formatRangeToParts(-990, -989)), true, "fsd=3 pre-1970 1ms diff is range");
}

// Without fractionalSecondDigits: any millisecond difference within the same second collapses.
{
  const dtf = makeFormatter(undefined);
  assert.sameValue(dtf.formatRange(0, 999), "00:00:00", "no fsd collapses sub-second diff");
  assert.sameValue(allShared(dtf.formatRangeToParts(0, 999)), true, "no fsd parts shared");
  assert.sameValue(dtf.formatRange(-1000, -1), "23:59:59", "no fsd pre-1970 collapses sub-second diff");
  assert.sameValue(allShared(dtf.formatRangeToParts(-1000, -1)), true, "no fsd pre-1970 parts shared");
}
