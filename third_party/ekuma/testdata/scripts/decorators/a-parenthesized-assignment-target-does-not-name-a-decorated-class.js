// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A decorated anonymous class assigned to a parenthesized target gets no name"
flags: [noStrict]
---*/

let a, b;
const names = [];
const rec = (v, ctx) => {
	names.push(ctx.name);
};
(a) = @rec class {};
(b) ??= @rec class {};
(globalThis_paren_target) = @rec class {};
let c = @rec class {};
assert.sameValue(names.length, 4, "the decorated classes");
assert.sameValue(names[0], undefined, "an assignment");
assert.sameValue(names[1], undefined, "a logical assignment");
assert.sameValue(names[2], undefined, "an assignment to an undeclared variable");
assert.sameValue(names[3], "c", "a lexical declaration");
