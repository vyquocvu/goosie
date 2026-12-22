// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Relational comparisons order a lone lead surrogate followed by a private-use character after a surrogate pair with the same lead, by UTF-16 code units"
---*/

const a = "\ud83d\ue000";
const b = "😀!".slice(0, -1);
assert.sameValue(a > b, true, "a > b");
assert.sameValue(b < a, true, "b < a");
assert.sameValue(a >= b, true, "a >= b");
assert.sameValue(b <= a, true, "b <= a");
