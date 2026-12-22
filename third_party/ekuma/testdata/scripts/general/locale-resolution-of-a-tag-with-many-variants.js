// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "resolving a language tag with many variants takes time linear in its length"
flags: [onlyStrict]
---*/

var variants = [];
for (var i = 0; i < 400000; i++) {
	variants.push(100000 + i);
}
var tag = "en-" + variants.join("-");
assert.sameValue(new Intl.NumberFormat(tag).resolvedOptions().locale, "en", "NumberFormat");
assert.sameValue(new Intl.DateTimeFormat(tag).resolvedOptions().locale, "en", "DateTimeFormat");
assert.sameValue(new Intl.Collator(tag).resolvedOptions().locale, "en", "Collator");
assert.sameValue(Intl.NumberFormat.supportedLocalesOf(tag)[0].length, tag.length, "supportedLocalesOf");
