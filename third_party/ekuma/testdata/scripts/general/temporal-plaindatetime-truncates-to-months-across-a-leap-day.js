// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "PlainDateTime.until truncates the number of months across a leap day"
---*/

assert.sameValue(Temporal.PlainDateTime.from("2023-03-31T00:00:00").until(
	"2024-02-29T12:00:00",
	{ largestUnit: "year", smallestUnit: "month", roundingMode: "trunc" },
).toString(), "P11M");
