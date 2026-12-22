// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "format of Intl.ListFormat gives the joined parts of formatToParts, whose elements are the items unchanged, for each type and style in several locales, including items that look like pattern syntax or are lone surrogates"
---*/

const locales = ["es", "en", "he", "ar", "ja", "fr"];
const types = ["conjunction", "disjunction", "unit"];
const styles = ["long", "short", "narrow"];
const lists = [
	[],
	[""],
	["{0}"],
	["{"],
	["{{0}"],
	["{0}", "{1}"],
	["{", "}", "'", "{{0}"],
	["\uD800", "\uDC00", "{0}\uD800", "'"],
	["a", "i", "o", "u", "{0}"],
];

for (const locale of locales) {
	for (const type of types) {
		for (const style of styles) {
			const lf = new Intl.ListFormat(locale, {type, style});
			for (const items of lists) {
				const parts = lf.formatToParts(items);
				assert.sameValue(parts.map((p) => p.value).join(""), lf.format(items));
				const elements = parts.filter((p) => p.type === "element").map((p) => p.value);
				assert.sameValue(elements.length, items.length);
				for (let i = 0; i < items.length; i++) {
					assert.sameValue(elements[i], items[i]);
				}
			}
		}
	}
}
