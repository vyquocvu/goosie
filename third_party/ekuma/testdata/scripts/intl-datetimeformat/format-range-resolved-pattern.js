// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "formatRange uses the resolved pattern skeleton for standalone months, non-Gregorian eras, and CJK month-day ranges"
---*/

// Single-month ranges keep standalone forms, resolved digit widths, and omit unrequested years.
const enMonth2 = new Intl.DateTimeFormat("en-US", {
	month: "2-digit",
	timeZone: "UTC",
});
assert.sameValue(
	enMonth2.formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2024-02-09T00:00:00Z")),
	"01 \u2013 02"
);
assert.sameValue(
	enMonth2.formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2025-03-09T00:00:00Z")),
	"01 \u2013 03"
);
assert.sameValue(
	enMonth2.formatRangeToParts(new Date("2024-01-05T00:00:00Z"), new Date("2025-03-09T00:00:00Z"))
		.some(p => p.type === "year"),
	false
);

assert.sameValue(
	new Intl.DateTimeFormat("de-DE", {
		month: "numeric",
		timeZone: "UTC",
	}).formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2024-02-09T00:00:00Z")),
	"1\u2009\u2013\u20092"
);
assert.sameValue(
	new Intl.DateTimeFormat("de-DE", {
		month: "short",
		timeZone: "UTC",
	}).formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2024-02-09T00:00:00Z")),
	"Jan\u2009\u2013\u2009Feb"
);
assert.sameValue(
	new Intl.DateTimeFormat("fi-FI", {
		month: "short",
		timeZone: "UTC",
	}).formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2024-03-09T00:00:00Z")),
	"tammi\u2013maalis"
);
assert.sameValue(
	new Intl.DateTimeFormat("cs-CZ", {
		month: "long",
		timeZone: "UTC",
	}).formatRange(new Date("2024-01-05T00:00:00Z"), new Date("2025-03-09T00:00:00Z")),
	"leden\u2009\u2013\u2009b\u0159ezen"
);

// Non-Gregorian ranges preserve the resolved era field and its width.
const d2020 = new Date("2020-01-15T00:00:00Z");
const d2024 = new Date("2024-03-20T00:00:00Z");
assert.sameValue(
	new Intl.DateTimeFormat("th-TH", {
		year: "numeric",
		timeZone: "UTC",
	}).formatRange(d2020, d2024),
	"\u0e1e.\u0e28. 2563\u20132567"
);
assert.sameValue(
	new Intl.DateTimeFormat("he-IL", {
		calendar: "japanese",
		year: "numeric",
		timeZone: "UTC",
	}).formatRange(d2020, d2024),
	"Reiwa 2\u20136"
);
assert.sameValue(
	new Intl.DateTimeFormat("ja-JP", {
		calendar: "buddhist",
		year: "numeric",
		timeZone: "UTC",
	}).formatRange(d2020, d2024),
	"\u4ecf\u66a62563\u5e74\uff5e2567\u5e74"
);
assert.sameValue(
	new Intl.DateTimeFormat("en-US", {
		calendar: "japanese",
		year: "numeric",
		month: "numeric",
		day: "numeric",
		timeZone: "UTC",
	}).formatRange(d2020, d2024),
	"1/15/2 \u2013 3/20/6 R"
);

// CJK month+day cross-year ranges stay consistent with the resolved numeric month pattern and keep years.
const d2024Jan = new Date("2024-01-05T00:00:00Z");
const d2025Mar = new Date("2025-03-09T00:00:00Z");
assert.sameValue(
	new Intl.DateTimeFormat("zh-CN", {
		month: "long",
		day: "numeric",
		timeZone: "UTC",
	}).formatRange(d2024Jan, d2025Mar),
	"2024/1/5 \u2013 2025/3/9"
);
assert.sameValue(
	new Intl.DateTimeFormat("ja-JP", {
		month: "narrow",
		day: "numeric",
		timeZone: "UTC",
	}).formatRange(d2024Jan, d2025Mar),
	"2024/01/05\uff5e2025/03/09"
);
assert.sameValue(
	new Intl.DateTimeFormat("zh-CN", {
		month: "narrow",
		day: "numeric",
		timeZone: "UTC",
	}).formatRange(d2024Jan, d2025Mar),
	"2024/1/5 \u2013 2025/3/9"
);
