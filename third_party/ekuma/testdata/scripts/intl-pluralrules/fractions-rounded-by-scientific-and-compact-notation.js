// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Plural selection with scientific and compact notation applies the fraction digits to the scaled value"
---*/

const scientific = new Intl.PluralRules("en", {notation: "scientific", maximumFractionDigits: 0});
assert.sameValue(scientific.select(0.9), "other");
assert.sameValue(scientific.selectRange(0.9, 1.0), "other");
assert.sameValue(new Intl.PluralRules("en", {notation: "compact", minimumFractionDigits: 4}).select(1000), "other");
