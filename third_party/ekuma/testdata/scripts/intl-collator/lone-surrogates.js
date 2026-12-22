// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "lone surrogates sort as unassigned code points, as in ICU"
---*/

const compare = new Intl.Collator("en").compare;
assert.sameValue(compare("\uD800", "\uFFFD"), -1);
assert.sameValue(compare("\uDFFF", "\uE000"), -1);
assert.sameValue(new Intl.Collator("en", {sensitivity: "base"}).compare("\uD800", "\uDC00"), -1);
assert.sameValue(compare("\uD800a\u0301\u0323", "\uD800a\u0323\u0301"), 0);
