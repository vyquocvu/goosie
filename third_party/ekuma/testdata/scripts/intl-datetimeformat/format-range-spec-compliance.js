// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "DateTimeFormat.prototype.formatRange handles reversed fallback sources, offset zone names, DST fall-back zones, and flexible day periods"
---*/

// 1. Reversed {1}-first intervalFormatFallback (kek) assigns endRange to {1} and startRange to {0}.
const kek = new Intl.DateTimeFormat("kek", {
	year: "numeric",
	month: "2-digit",
	day: "2-digit",
	second: "2-digit",
	timeZone: "UTC",
});
const kekParts = kek.formatRangeToParts(
	new Date("2024-01-10T00:00:11Z"),
	new Date("2025-02-20T00:00:22Z")
);
const endYear = kekParts.find(p => p.type === "year" && p.value === "2025");
const startYear = kekParts.find(p => p.type === "year" && p.value === "2024");
assert.sameValue(endYear.source, "endRange");
assert.sameValue(startYear.source, "startRange");
const sepIndex = kekParts.findIndex(p => p.type === "literal" && p.value.includes("\u2013"));
assert.sameValue(kekParts[sepIndex].source, "shared");
for (let i = 0; i < sepIndex; i++) {
	assert.sameValue(kekParts[i].source, "endRange", "part " + i);
}
for (let i = sepIndex + 1; i < kekParts.length; i++) {
	assert.sameValue(kekParts[i].source, "startRange", "part " + i);
}

// 2. timeZoneName shortOffset and longOffset are preserved in formatRange.
const shortOff = new Intl.DateTimeFormat("en-US", {
	hour: "numeric",
	minute: "2-digit",
	timeZone: "UTC",
	timeZoneName: "shortOffset",
});
const shortOffStr = shortOff.formatRange(
	new Date("2024-06-01T10:00:00Z"),
	new Date("2024-06-01T12:00:00Z")
);
assert.sameValue(shortOffStr.includes("GMT"), true, shortOffStr);

const longOff = new Intl.DateTimeFormat("en-US", {
	year: "numeric",
	month: "2-digit",
	day: "2-digit",
	timeZone: "Asia/Kolkata",
	timeZoneName: "longOffset",
});
const longOffParts = longOff.formatRangeToParts(
	new Date("2024-06-15T12:00:00Z"),
	new Date("2025-07-22T12:00:00Z")
);
assert.sameValue(longOffParts.filter(p => p.type === "timeZoneName").length, 2);
assert.sameValue(longOffParts.some(p => p.value === "GMT+05:30"), true);

// 3. DST fall-back repeated wall-clock times with distinct zone names/offsets do not collapse to shared.
const edt = new Date("2024-11-03T05:30:00Z"); // 1:30 AM EDT
const est = new Date("2024-11-03T06:30:00Z"); // 1:30 AM EST

const nyShort = new Intl.DateTimeFormat("en-US", {
	hour: "numeric",
	minute: "2-digit",
	timeZone: "America/New_York",
	timeZoneName: "short",
});
assert.sameValue(nyShort.formatRange(edt, est), "1:30 AM EDT \u2013 1:30 AM EST");

const nyOffset = new Intl.DateTimeFormat("en-US", {
	hour: "numeric",
	minute: "2-digit",
	timeZone: "America/New_York",
	timeZoneName: "shortOffset",
});
assert.sameValue(nyOffset.formatRange(edt, est), "1:30 AM GMT-4 \u2013 1:30 AM GMT-5");

const nyGeneric = new Intl.DateTimeFormat("en-US", {
	hour: "numeric",
	minute: "2-digit",
	timeZone: "America/New_York",
	timeZoneName: "shortGeneric",
});
assert.sameValue(nyGeneric.formatRange(edt, est), "1:30 AM ET");
assert.sameValue(nyGeneric.formatRangeToParts(edt, est).every(p => p.source === "shared"), true);

// 4. Flexible dayPeriod ('B') distinguishes distinct periods within the same AM/PM half.
const dp = new Intl.DateTimeFormat("en-US", {
	dayPeriod: "long",
	timeZone: "UTC",
});
assert.sameValue(
	dp.formatRange(new Date("2024-06-01T13:00:00Z"), new Date("2024-06-01T20:00:00Z")),
	"in the afternoon \u2013 in the evening"
);
assert.sameValue(
	dp.formatRange(new Date("2024-06-01T13:00:00Z"), new Date("2024-06-01T14:00:00Z")),
	"in the afternoon"
);
assert.sameValue(
	dp.formatRangeToParts(new Date("2024-06-01T13:00:00Z"), new Date("2024-06-01T14:00:00Z"))
		.every(p => p.source === "shared"),
	true
);
