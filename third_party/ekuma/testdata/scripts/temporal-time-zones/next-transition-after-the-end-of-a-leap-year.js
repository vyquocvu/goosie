// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The next transition after the last day of a leap year"
---*/

const next = Temporal.Instant.from("2000-12-31T12:00Z").toZonedDateTimeISO("Europe/Berlin").getTimeZoneTransition("next");
assert.sameValue(String(next?.toInstant()), "2001-03-25T01:00:00Z");
