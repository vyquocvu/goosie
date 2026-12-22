// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "String.replace expands dollar substitutions in string and RegExp matches"
---*/

const r1 = "abc def".replace("def", "[$&|$$|$\x60|$'|$1|$<x>]");
const r2 = "foo bar foo".replace(/foo/g, "($&)");
const r3 = "a12 b34".replace(/([a-z])(\d)(\d)/g, "$3$2$1-$0-$00-$01-$12-$99-$$");
const r4 = "ab".replace(/(a)?(b)/, "[$1:$2]");

assert.sameValue(r1, "abc [def|$|abc ||$1|$<x>]");
assert.sameValue(r2, "(foo) bar (foo)");
assert.sameValue(r3, "21a-$0-$00-a-a2-$99-$ 43b-$0-$00-b-b2-$99-$");
assert.sameValue(r4, "[a:b]");
