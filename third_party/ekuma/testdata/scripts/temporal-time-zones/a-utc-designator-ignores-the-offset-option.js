// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "ZonedDateTime.from takes the instant of a string with the UTC designator Z whatever its offset option"
---*/

assert.sameValue(
	Temporal.ZonedDateTime.from("2020-01-01T00:00:00Z[America/New_York]", { offset: "ignore" }).toString(),
	"2019-12-31T19:00:00-05:00[America/New_York]",
	"offset ignore");
assert.sameValue(
	Temporal.ZonedDateTime.from("2020-03-08T02:30:00Z[America/New_York]", { offset: "ignore", disambiguation: "reject" }).toString(),
	"2020-03-07T21:30:00-05:00[America/New_York]",
	"offset ignore with disambiguation reject");
