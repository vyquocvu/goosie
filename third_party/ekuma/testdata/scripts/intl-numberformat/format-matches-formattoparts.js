// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "format and formatRange of Intl.NumberFormat give the joined parts of formatToParts and formatRangeToParts for each style and notation in several locales, including extreme values"
---*/

const locales = ["en-US", "fr-FR", "es-ES", "ar-EG", "de-DE", "ja-JP", "pl-PL", "ru-RU", "sl-SI", "sr-RS", "hi-IN"];
const optionSets = [
	{style: "decimal", notation: "standard"},
	{style: "decimal", notation: "scientific"},
	{style: "decimal", notation: "engineering"},
	{style: "decimal", notation: "compact", compactDisplay: "short"},
	{style: "decimal", notation: "compact", compactDisplay: "long"},
	{style: "percent", notation: "standard"},
	{style: "currency", currency: "USD", currencyDisplay: "symbol", notation: "standard"},
	{style: "currency", currency: "USD", currencyDisplay: "name", notation: "scientific"},
	{style: "unit", unit: "meter", unitDisplay: "short", notation: "standard"},
	{style: "unit", unit: "meter", unitDisplay: "long", notation: "engineering"},
];
const values = [
	0, -0, 1, -1, 12.345, -1234.5, 1e-308, 5e-324,
	1e20, 1e21, 1e25, 1e26, 1e308, -1e308,
	10n ** 500n, -(10n ** 500n),
	Infinity, -Infinity, NaN,
];
const ranges = [
	[0, 0],
	[-0, 0],
	[-100, 100],
	[1, 1500],
	[1e20, 1e25],
	[-1e308, 1e308],
	[0, Infinity],
];
const joined = (parts) => parts.map((p) => p.value).join("");

for (const locale of locales) {
	for (const options of optionSets) {
		const nf = new Intl.NumberFormat(locale, options);
		for (const v of values) {
			assert.sameValue(joined(nf.formatToParts(v)), nf.format(v));
		}
		for (const [x, y] of ranges) {
			assert.sameValue(joined(nf.formatRangeToParts(x, y)), nf.formatRange(x, y));
		}
	}
}
