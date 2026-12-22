// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "select and selectRange of Intl.PluralRules return one of the resolved plural categories, which include other, for each type and notation in several locales, and notations scale the value they select for"
---*/

const locales = ["en", "fr", "ar", "pl", "ru", "sl", "sr", "ja"];
const types = ["cardinal", "ordinal"];
const notations = [
	{notation: "standard"},
	{notation: "scientific"},
	{notation: "engineering"},
	{notation: "compact", compactDisplay: "short"},
	{notation: "compact", compactDisplay: "long"},
];
const values = [0, -0, 1, -1, 1.5, 2, 5, 11, 21, 1000, 1000000, 1e20, 1e25, 1e308, -1e308, Infinity, -Infinity, NaN];
const ranges = [
	[0, 1],
	[1, 2],
	[1, 1000],
	[1000, 1000000],
	[1e20, 1e25],
	[1e100, 1e308],
];

for (const locale of locales) {
	for (const type of types) {
		for (const options of notations) {
			const pr = new Intl.PluralRules(locale, {type, ...options});
			const categories = pr.resolvedOptions().pluralCategories;
			assert.sameValue(categories.includes("other"), true);
			for (const v of values) {
				assert.sameValue(categories.includes(pr.select(v)), true);
			}
			for (const [x, y] of ranges) {
				assert.sameValue(categories.includes(pr.selectRange(x, y)), true);
			}
		}
	}
}

assert.sameValue(new Intl.PluralRules("fr", {notation: "compact", compactDisplay: "long"}).select(1000000), "many");
assert.sameValue(new Intl.PluralRules("en", {notation: "scientific"}).select(1000), "other");
assert.sameValue(new Intl.PluralRules("en", {notation: "engineering"}).select(1000), "other");
assert.sameValue(new Intl.PluralRules("en", {notation: "standard"}).select(1), "one");
