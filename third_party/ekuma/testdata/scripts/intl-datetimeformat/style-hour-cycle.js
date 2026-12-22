// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Changing the hour cycle preserves the full date style and its connector"
---*/

for (const [locale, options, prefix] of [
	["ja", {hour12: true}, "1970年1月1日木曜日 "],
	["en-US", {hourCycle: "h23"}, "Thursday, January 1, 1970 at "],
	["es-u-hc-h12", {}, "jueves, 1 de enero de 1970, "],
]) {
	const time = {...options, timeStyle: "short", timeZone: "UTC"};
	const combined = new Intl.DateTimeFormat(locale, {...time, dateStyle: "full"});
	assert.sameValue(combined.format(0), prefix + new Intl.DateTimeFormat(locale, time).format(0), locale);
}
