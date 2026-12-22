// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Plural selection with compact, scientific and engineering notation chooses the exponent of a negative value after directional rounding"
---*/

const select = (locale, notation, roundingMode, x) =>
	new Intl.PluralRules(locale, {notation, roundingMode, maximumFractionDigits: 0}).select(x);

assert.sameValue(select("fr", "compact", "ceil", -999999.9), "other");
assert.sameValue(select("fr", "compact", "floor", -999999.9), "many");
assert.sameValue(select("fr", "compact", "halfCeil", -999500), "other");
assert.sameValue(select("fr", "compact", "halfFloor", -999500), "many");
assert.sameValue(select("en", "scientific", "ceil", -0.99), "other");
assert.sameValue(select("en", "scientific", "floor", -0.99), "one");
assert.sameValue(select("en", "scientific", "halfCeil", -0.95), "other");
assert.sameValue(select("en", "scientific", "halfFloor", -0.95), "one");
assert.sameValue(select("en", "engineering", "ceil", -0.9999), "other");
assert.sameValue(select("en", "engineering", "floor", -0.9999), "one");
assert.sameValue(select("en", "engineering", "halfCeil", -0.9995), "other");
assert.sameValue(select("en", "engineering", "halfFloor", -0.9995), "one");
