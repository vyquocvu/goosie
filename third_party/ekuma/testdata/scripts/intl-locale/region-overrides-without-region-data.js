// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A region override takes the calendars, week data and hour cycles of its region; without data of its own, it takes those of the world when the world contains it, and those of the region of the locale otherwise"
---*/

function assertArray(actual, expected, message) {
	assert.sameValue(actual.length, expected.length, message);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], message);
	}
}

assertArray(new Intl.Locale("th-TH-u-rg-uszzzz").getCalendars(), ["gregory"]);

const uganda = new Intl.Locale("en-US-u-rg-ugzzzz").getWeekInfo();
assert.sameValue(uganda.firstDay, 1);
assertArray(uganda.weekend, [7]);

// The world contains Antarctica, which has week data but no hour cycles of its own.
const antarctica = new Intl.Locale("en-US-u-rg-aqzzzz");
assert.sameValue(antarctica.getWeekInfo().firstDay, 1);
assertArray(antarctica.getWeekInfo().weekend, [6, 7]);
assertArray(antarctica.getHourCycles(), ["h23"]);

// The world contains Outlying Oceania, a macroregion without data of its own.
const qoSuffix = "-u-rg-qozzzz";
assertArray(new Intl.Locale("th-TH" + qoSuffix).getCalendars(), ["gregory"]);
const qoWeek = new Intl.Locale("ar-SA" + qoSuffix).getWeekInfo();
assert.sameValue(qoWeek.firstDay, 1);
assertArray(qoWeek.weekend, [6, 7]);
assertArray(new Intl.Locale("en-US" + qoSuffix).getHourCycles(), ["h23"]);

// The world contains neither the unknown region, a private use code nor an unassigned code.
for (const rg of ["zz", "aa", "ab", "999"]) {
	const suffix = "-u-rg-" + rg + "zzzz";
	assertArray(new Intl.Locale("th-TH" + suffix).getCalendars(), ["buddhist", "gregory"], rg);
	const week = new Intl.Locale("ar-SA" + suffix).getWeekInfo();
	assert.sameValue(week.firstDay, 7, rg);
	assertArray(week.weekend, [5, 6], rg);
	assertArray(new Intl.Locale("en-US" + suffix).getHourCycles(), ["h12"], rg);
}
