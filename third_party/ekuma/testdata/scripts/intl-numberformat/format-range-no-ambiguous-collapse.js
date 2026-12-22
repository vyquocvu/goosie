// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "formatRange does not collapse compact affixes or bidi-wrapped single-rune signs/symbols in a way that causes collisions"
---*/

// Compact notation: [3, 5000] and [3000, 5000] must stay distinct.
const enLong = new Intl.NumberFormat("en-US", {
	notation: "compact",
	compactDisplay: "long",
});
assert.sameValue(enLong.formatRange(3, 5000), "3\u20135 thousand");
assert.sameValue(enLong.formatRange(3000, 5000), "3 thousand \u2013 5 thousand");
assert.sameValue(enLong.formatRange(3, 5000) !== enLong.formatRange(3000, 5000), true);

// Bidi_Control + minus sign: [-10, -5] and [-10, 5] must stay distinct.
const ptArab = new Intl.NumberFormat("pt-PT-u-nu-arab");
assert.sameValue(ptArab.formatRange(-10, -5), "\u061c-\u0661\u0660 - \u061c-\u0665");
assert.sameValue(ptArab.formatRange(-10, 5), "\u061c-\u0661\u0660 - \u0665");
assert.sameValue(ptArab.formatRange(-10, -5) !== ptArab.formatRange(-10, 5), true);

const he = new Intl.NumberFormat("he-IL");
assert.sameValue(he.formatRange(-10, -5), "\u200e-10 \u2013 \u200e-5");
assert.sameValue(he.formatRange(-10, 5), "\u200e-10 \u2013 5");
assert.sameValue(he.formatRange(-10, -5) !== he.formatRange(-10, 5), true);

// Bidi_Control + single-code-point currency symbol: must not collapse.
const faJPY = new Intl.NumberFormat("fa-IR", {
	style: "currency",
	currency: "JPY",
	currencyDisplay: "narrowSymbol",
});
assert.sameValue(faJPY.formatRange(10, 20), "\u200e\u00a5\u06f1\u06f0 \u2013 \u200e\u00a5\u06f2\u06f0");

// Multi-character currency symbol with negative range: [-10, -5] and [-10, 5] stay distinct.
const enCA = new Intl.NumberFormat("en-CA", {
	style: "currency",
	currency: "USD",
});
assert.sameValue(enCA.formatRange(-10, -5) !== enCA.formatRange(-10, 5), true);
