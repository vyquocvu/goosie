// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "compare of Intl.Collator is reflexive, antisymmetric and transitive for each option in several locales over strings with digits, punctuation, combining marks, contractions and lone surrogates"
---*/

const locales = ["en", "sv", "es", "de", "ja", "ar"];
const optionSets = [
	{},
	{numeric: true},
	{sensitivity: "base"},
	{ignorePunctuation: true},
	{caseFirst: "upper"},
];
const items = [
	"", "a", "A", "b", "2", "10", "a2", "a10", "a-b", "ab",
	"e\u0301", "\u00e9", "ch", "ll", "ö", "日本", "😀",
	"\uD800", "\uDC00", "\uD800a", "a\uD800", "\uDC00\uD800",
];
const n = items.length;

for (const locale of locales) {
	for (const options of optionSets) {
		const collator = new Intl.Collator(locale, options);
		const order = items.map((x) => items.map((y) => Math.sign(collator.compare(x, y))));
		for (let i = 0; i < n; i++) {
			assert.sameValue(order[i][i], 0);
			for (let j = i + 1; j < n; j++) {
				assert.sameValue(order[i][j] + order[j][i], 0);
			}
		}
		// For x <= y <= z, x and z are equal if both steps are, and x < z otherwise.
		for (let i = 0; i < n; i++) {
			for (let j = 0; j < n; j++) {
				if (order[i][j] > 0) {
					continue;
				}
				for (let k = 0; k < n; k++) {
					if (order[j][k] > 0) {
						continue;
					}
					assert.sameValue(order[i][k], order[i][j] === 0 && order[j][k] === 0 ? 0 : -1);
				}
			}
		}
	}
}
