// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp accepts the WSpace Unicode binary property alias with u and v flags"
---*/

assert.sameValue(new RegExp("\\p{WSpace}", "u").test(" "), true);
assert.sameValue(new RegExp("\\p{WSpace}", "u").test("a"), false);
assert.sameValue(new RegExp("\\P{WSpace}", "u").test("a"), true);
assert.sameValue(new RegExp("\\P{WSpace}", "u").test(" "), false);
assert.sameValue(new RegExp("\\p{WSpace}", "v").test("\t"), true);
assert.sameValue(new RegExp("\\P{WSpace}", "v").test("z"), true);
