// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The offset time zones +00:00 and -00:00 are named like GMT in each timeZoneName style, and another offset time zone gets offset names for the specific and generic styles"
---*/

const styles = ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"];
function check(locale, timeZone, expected) {
	for (const [i, timeZoneName] of styles.entries()) {
		assert.sameValue(new Intl.DateTimeFormat(locale, {timeZone, timeZoneName}).format(0), expected[i]);
	}
}

const en = [
	"1/1/1970, GMT",
	"1/1/1970, Greenwich Mean Time",
	"1/1/1970, GMT+0",
	"1/1/1970, GMT+00:00",
	"1/1/1970, GMT",
	"1/1/1970, Greenwich Mean Time",
];
check("en-US", "+00:00", en);
check("en-US", "-00:00", en);

const ja = [
	"1970/1/1 GMT+0",
	"1970/1/1 グリニッジ標準時",
	"1970/1/1 GMT+0",
	"1970/1/1 GMT+00:00",
	"1970/1/1 GMT+0",
	"1970/1/1 グリニッジ標準時",
];
check("ja-JP", "+00:00", ja);
check("ja-JP", "-00:00", ja);

check("en-US", "+05:30", [
	"1/1/1970, GMT+5:30",
	"1/1/1970, GMT+05:30",
	"1/1/1970, GMT+5:30",
	"1/1/1970, GMT+05:30",
	"1/1/1970, GMT+5:30",
	"1/1/1970, GMT+05:30",
]);
