// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "select and selectRange convert inputs with ToIntlMathematicalValue (preserving >53-bit strings, fractional precision, and BigInts)"
---*/

const plural = new Intl.PluralRules("ru");
const value = "100000000000000000021";
assert.sameValue(plural.select(value), "one");
assert.sameValue(plural.select(BigInt(value)), "one");
assert.sameValue(plural.select(Number(value)), "many");

const english = new Intl.PluralRules("en", {maximumFractionDigits: 20});
assert.sameValue(english.selectRange(1n, 2), "other");
assert.sameValue(english.selectRange(1, 2n), "other");
assert.sameValue(english.selectRange(1n, 2n), "other");
assert.sameValue(english.selectRange(1n, 1n), "one");
assert.sameValue(english.select("1.00000000000000000001"), "other");
assert.sameValue(english.selectRange("1.00000000000000000001", "1.00000000000000000002"), "other");
