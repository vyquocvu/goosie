// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A compact unit with automatic grouping groups the largest safe integer, and unit and currency patterns in Persian, Hebrew and Arabic keep their bidirectional marks in literal parts"
---*/

function assertParts(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i].type, expected[i][0]);
		assert.sameValue(actual[i].value, expected[i][1]);
	}
}

assert.sameValue(new Intl.NumberFormat("en-US", {
	notation: "compact",
	style: "unit",
	unit: "byte",
	unitDisplay: "narrow",
	useGrouping: "auto",
}).format(-9007199254740991), "-9007TB");

assertParts(new Intl.NumberFormat("fa-IR-u-nu-arabext", {
	style: "unit",
	unit: "kilometer-per-hour",
	unitDisplay: "narrow",
	signDisplay: "exceptZero",
}).formatToParts(0.004).slice(-2), [["literal", "\u200e "], ["unit", "km/h"]]);

assertParts(new Intl.NumberFormat("he-IL", {
	style: "unit",
	unit: "byte",
	unitDisplay: "narrow",
	signDisplay: "always",
}).formatToParts(-0.001).slice(0, 2), [["unit", "B"], ["literal", "\u200f\u200e"]]);

assertParts(new Intl.NumberFormat("ar-EG-u-nu-arab", {
	style: "currency",
	currency: "KWD",
	currencyDisplay: "symbol",
	notation: "compact",
	signDisplay: "never",
}).formatToParts(-1234.5).slice(-2), [["currency", "د.ك."], ["literal", "\u200f"]]);
