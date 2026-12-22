// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Values that a rounding increment truncates to zero select the plural category of zero in each notation, and a range of two such zeros selects the category of zero"
---*/

const cases = [
	{
		notation: "scientific",
		values: [0, -0, 10, 100, 0.1, -0.1],
		ranges: [[0, 10], [10, 100], [0.1, 10], [-10, 10]],
	},
	{
		notation: "engineering",
		values: [0, -0, 1000, 1e6, 0.001, -0.001],
		ranges: [[0, 1000], [1000, 1e6], [0.001, 1000], [-1000, 1000]],
	},
	{
		notation: "compact",
		values: [0, -0, 1000, 1e6, 0.1, -1000],
		ranges: [[0, 1000], [1000, 1e6], [0.1, 1000], [-1000, 1000]],
	},
];
for (const {notation, values, ranges} of cases) {
	const russianIntegers = new Intl.PluralRules("ru", {
		notation,
		roundingIncrement: 5,
		roundingMode: "trunc",
		minimumFractionDigits: 0,
		maximumFractionDigits: 0,
	});
	for (const v of values) {
		assert.sameValue(russianIntegers.select(v), "many");
	}

	const russianFractions = new Intl.PluralRules("ru", {
		notation,
		roundingIncrement: 500,
		roundingMode: "trunc",
		minimumFractionDigits: 2,
		maximumFractionDigits: 2,
	});
	for (const v of values) {
		assert.sameValue(russianFractions.select(v), "other");
	}

	// Latvian selects zero for 0 and other for a range from zero to zero, but a range whose ends
	// format the same selects the category of its start.
	const latvian = new Intl.PluralRules("lv", {
		notation,
		roundingIncrement: 5,
		roundingMode: "trunc",
		minimumFractionDigits: 0,
		maximumFractionDigits: 0,
	});
	for (const [a, b] of ranges) {
		assert.sameValue(latvian.selectRange(a, b), "zero");
	}
}
