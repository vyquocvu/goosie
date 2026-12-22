// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Temporal PlainDate to PlainDateTime conversion enforces ISODateTimeWithinLimits"
---*/

function throwsRangeError(fn) {
	try {
		fn();
	} catch (e) {
		assert.sameValue(e instanceof RangeError, true);
		return;
	}
	throw new Test262Error("expected RangeError");
}

// PlainDate -271821-04-19 is valid (noon is within limits), but midnight is below nsMinDateTime.
const minPD = Temporal.PlainDate.from("-271821-04-19");
throwsRangeError(() => Temporal.PlainDateTime.compare(minPD, minPD));
throwsRangeError(() => Temporal.PlainDateTime.from("-271821-04-19T00:00:00.000000001").equals(minPD));
throwsRangeError(() => Temporal.PlainDateTime.from(minPD));

// PlainDate -271821-04-20 has midnight within limits and converts cleanly.
const nextPD = Temporal.PlainDate.from("-271821-04-20");
assert.sameValue(Temporal.PlainDateTime.compare(nextPD, nextPD), 0);
assert.sameValue(Temporal.PlainDateTime.from("-271821-04-20T00:00:00").equals(nextPD), true);
