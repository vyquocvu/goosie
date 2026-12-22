// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "NonISODateAdd accepts large in-range year and month deltas across all 15 non-ISO calendars"
---*/

const calendars = [
	"buddhist", "chinese", "coptic", "dangi", "ethioaa", "ethiopic",
	"gregory", "hebrew", "indian", "islamic-civil", "islamic-tbla",
	"islamic-umalqura", "japanese", "persian", "roc",
];

for (const cal of calendars) {
	const d1 = Temporal.PlainDate.from(`-271821-04-19[u-ca=${cal}]`);
	const d2 = Temporal.PlainDate.from(`+275760-09-13[u-ca=${cal}]`);

	// Adding 500,000 years stays within Temporal limits.
	const addedY = d1.add({ years: 500000 });
	assert.sameValue(addedY.calendarId, cal);

	// Adding 4,000,000 months stays within Temporal limits.
	const addedM = d1.add({ months: 4000000 });
	assert.sameValue(addedM.calendarId, cal);

	// d1.until(d2) roundtrips through d1.add(diff).
	const diff = d1.until(d2, { largestUnit: "year" });
	assert.sameValue(d1.add(diff).toString(), d2.toString());

	// Rounding until with smallestUnit: "year" calls DateAdd internally (use a target
	// whose next year bracket still stays within Temporal limits).
	const dMid = Temporal.PlainDate.from(`+270000-09-13[u-ca=${cal}]`);
	const rounded = d1.until(dMid, { largestUnit: "year", smallestUnit: "year" });
	assert.sameValue(rounded.years > 500000, true);
}
