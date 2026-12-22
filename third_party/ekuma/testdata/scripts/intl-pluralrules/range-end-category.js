// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Plural ranges use the end category unless a cardinal range rule overrides it"
---*/

const ordinal = new Intl.PluralRules("en", {type: "ordinal"});
assert.sameValue(ordinal.selectRange(1, 2), "two");
assert.sameValue(ordinal.selectRange(1, 3), "few");

// English has an explicit cardinal rule for other to one.
assert.sameValue(new Intl.PluralRules("en").selectRange(0, 1), "other");
assert.sameValue(ordinal.selectRange(0, 1), "one");

// Breton has no range table.
assert.sameValue(new Intl.PluralRules("br").selectRange(0, 1), "one");
