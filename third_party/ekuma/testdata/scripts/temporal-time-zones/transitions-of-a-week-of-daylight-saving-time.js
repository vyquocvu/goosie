// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The transitions of America/Boa_Vista, which observed daylight saving time for one week in October 2000"
---*/

function transition(instant, direction) {
	const z = Temporal.Instant.from(instant).toZonedDateTimeISO("America/Boa_Vista");
	const change = z.getTimeZoneTransition(direction);
	return change && change.toInstant();
}
assert.sameValue(String(transition("2000-10-01T00:00Z", "next")), "2000-10-08T04:00:00Z", "the next transition");
assert.sameValue(String(transition("2000-10-20T00:00Z", "previous")), "2000-10-15T03:00:00Z", "the previous transition");
assert.sameValue(String(Temporal.ZonedDateTime.from("2000-10-08T12:00[America/Boa_Vista]").toInstant()), "2000-10-08T15:00:00Z", "local noon");
