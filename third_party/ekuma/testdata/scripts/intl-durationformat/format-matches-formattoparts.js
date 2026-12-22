// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "format of Intl.DurationFormat gives the joined parts of formatToParts for each style in several locales, including negative durations and the largest fields"
---*/

const locales = ["en-US", "fr-FR", "ar-EG", "ja-JP", "sr-RS", "pl-PL"];
const styles = ["long", "short", "narrow", "digital"];
const durations = [
	{seconds: 0},
	{years: 1, months: 2, days: 3, hours: 4, minutes: 5, seconds: 6, milliseconds: 789},
	{hours: -1, minutes: -5, seconds: -9, milliseconds: -50},
	{seconds: 1, milliseconds: 234, microseconds: 567, nanoseconds: 890},
	{years: 4294967295, seconds: 1},
	{seconds: 9007199254740991, milliseconds: 999, microseconds: 999, nanoseconds: 999},
];

for (const locale of locales) {
	for (const style of styles) {
		const df = new Intl.DurationFormat(locale, {style});
		for (const d of durations) {
			assert.sameValue(df.formatToParts(d).map((p) => p.value).join(""), df.format(d));
		}
	}
}
