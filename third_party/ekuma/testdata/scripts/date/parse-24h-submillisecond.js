// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Date.parse and new Date reject 24:00:00 with non-zero sub-millisecond digits"
---*/

for (const invalid of [
  "1970-01-01T24:00:00.0001Z",
  "1970-01-01T24:00:00.0000001Z",
  "1970-01-01T24:00:00.000000001+00:00",
  "1970-01-01T24:00:00.0001",
  "1970-01-01T24:00:00.0001+09:00",
  "1970-01-01 24:00:00.0001Z",
]) {
  assert.sameValue(Number.isNaN(Date.parse(invalid)), true, `Date.parse(${invalid})`);
  assert.sameValue(Number.isNaN(new Date(invalid).getTime()), true, `new Date(${invalid})`);
}

for (const midnight of [
  "1970-01-01T24:00:00.000Z",
  "1970-01-01T24:00:00.0000Z",
  "1970-01-01T24:00:00.000000000Z",
]) {
  assert.sameValue(Date.parse(midnight), 86400000, `Date.parse(${midnight})`);
  assert.sameValue(new Date(midnight).getTime(), 86400000, `new Date(${midnight})`);
}

assert.sameValue(Date.parse("1970-01-01T23:59:59.9999Z"), 86399999, "23:59:59.9999Z truncated to ms");
assert.sameValue(new Date("1970-01-01T23:59:59.9999Z").getTime(), 86399999, "new Date 23:59:59.9999Z");
