// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "format and formatRange of Intl.DateTimeFormat give the joined parts of formatToParts and formatRangeToParts for styles and fields in several locales, including the ends of the time range"
---*/

const locales = ["en-US", "fr-FR", "ar-EG", "ja-JP", "de-DE", "hi-IN"];
const optionSets = [
	{dateStyle: "full", timeStyle: "long", timeZone: "UTC"},
	{dateStyle: "medium", timeStyle: "short", timeZone: "UTC"},
	{year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", timeZone: "UTC"},
	{era: "short", year: "numeric", month: "long", day: "numeric", timeZone: "UTC"},
];
const dates = [
	new Date(0),
	new Date(-1),
	new Date(Date.UTC(2024, 1, 29, 23, 59, 59)),
	new Date(Date.UTC(1999, 11, 31, 12, 0, 0)),
	new Date(Date.UTC(-100, 0, 1, 0, 0, 0)),
	new Date(8.64e15),
	new Date(-8.64e15),
];
const ranges = [
	[dates[0], dates[0]],
	[dates[0], new Date(3600 * 1000)],
	[dates[2], new Date(Date.UTC(2024, 2, 1, 0, 0, 0))],
	[dates[3], dates[2]],
	[dates[4], dates[2]],
];
const joined = (parts) => parts.map((p) => p.value).join("");

for (const locale of locales) {
	for (const options of optionSets) {
		const dtf = new Intl.DateTimeFormat(locale, options);
		for (const d of dates) {
			assert.sameValue(joined(dtf.formatToParts(d)), dtf.format(d));
		}
		for (const [a, b] of ranges) {
			assert.sameValue(joined(dtf.formatRangeToParts(a, b)), dtf.formatRange(a, b));
		}
	}
}
