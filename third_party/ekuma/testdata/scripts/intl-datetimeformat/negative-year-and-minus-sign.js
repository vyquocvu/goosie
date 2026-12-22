// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Negative era and related years preserve their sign, two-digit padding, and localized minus sign"
---*/

// Negative 2-digit eraYear keeps its minus sign and |y| % 100 digits.
const buddhist2 = new Intl.DateTimeFormat("en-u-ca-buddhist", {
	year: "2-digit",
	timeZone: "UTC",
});
assert.sameValue(buddhist2.format(Date.UTC(-600, 0, 1)), "-57 BE");
assert.sameValue(buddhist2.format(Date.UTC(-544, 0, 1)), "-01 BE");
assert.sameValue(buddhist2.format(Date.UTC(-643, 0, 1)), "-00 BE");
assert.sameValue(buddhist2.format(Date.UTC(-543, 0, 1)), "00 BE");

const persian2 = new Intl.DateTimeFormat("en-u-ca-persian", {
	year: "2-digit",
	timeZone: "UTC",
});
assert.sameValue(persian2.format(Date.UTC(500, 5, 1)), "-21 AP");

// Temporal.PlainDate.prototype.toLocaleString uses the same formatter.
assert.sameValue(
	Temporal.PlainDate.from({ year: -548, month: 1, day: 1, calendar: "buddhist" })
		.toLocaleString("en-u-ca-buddhist", { year: "2-digit" }),
	"-48 BE"
);

// Negative years use the locale and numbering system minusSign.
assert.sameValue(
	new Intl.DateTimeFormat("sv-u-ca-buddhist", {
		year: "numeric",
		timeZone: "UTC",
	}).format(Date.UTC(-600, 0, 1)),
	"\u221257 BE"
);
assert.sameValue(
	new Intl.DateTimeFormat("sv-u-ca-buddhist", {
		year: "2-digit",
		timeZone: "UTC",
	}).format(Date.UTC(-544, 0, 1)),
	"\u221201 BE"
);
assert.sameValue(
	new Intl.DateTimeFormat("ar-EG-u-ca-buddhist-nu-arab", {
		year: "numeric",
		timeZone: "UTC",
	}).format(Date.UTC(-600, 0, 1)),
	"\u061c-\u0665\u0667 BE"
);
assert.sameValue(
	new Intl.DateTimeFormat("fa-u-ca-persian", {
		year: "numeric",
		timeZone: "UTC",
	}).format(Date.UTC(500, 5, 1)),
	"\u200e\u2212\u06f1\u06f2\u06f1"
);
assert.sameValue(
	new Intl.DateTimeFormat("sv-u-ca-chinese", {
		year: "numeric",
		timeZone: "UTC",
	}).format(Date.UTC(-500, 0, 1)),
	"\u2212501(ji-hai)"
);

// formatToParts keeps the localized minus sign inside the year / relatedYear part.
const svYearPart = new Intl.DateTimeFormat("sv-u-ca-buddhist", {
	year: "2-digit",
	timeZone: "UTC",
}).formatToParts(Date.UTC(-643, 0, 1)).find(p => p.type === "year");
assert.sameValue(svYearPart.value, "\u221200");

const svRelatedYearPart = new Intl.DateTimeFormat("sv-u-ca-chinese", {
	year: "numeric",
	timeZone: "UTC",
}).formatToParts(Date.UTC(-500, 0, 1)).find(p => p.type === "relatedYear");
assert.sameValue(svRelatedYearPart.value, "\u2212501");
