// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "ClassDecoratorContext.name stringifies Symbol property keys while member decorators keep raw Symbols"
---*/

const out = [];
const d = (v, ctx) => {
	out.push([ctx.name, v.name]);
};

const o = {
	[Symbol("foo")]: @d class {},
	[Symbol()]: @d class {},
	[Symbol("")]: @d class {},
};
void o;

assert.sameValue(out.length, 3);
assert.sameValue(out[0][0], "[foo]");
assert.sameValue(out[0][1], "[foo]");
assert.sameValue(out[1][0], "");
assert.sameValue(out[1][1], "");
assert.sameValue(out[2][0], "[]");
assert.sameValue(out[2][1], "[]");

// Computed class field initializer with a Symbol key.
let fieldCtxName;
let fieldValName;
const symField = Symbol("bar");
class Outer {
	[symField] = @((v, ctx) => {
		fieldCtxName = ctx.name;
		fieldValName = v.name;
	}) class {};
}
new Outer();
assert.sameValue(fieldCtxName, "[bar]");
assert.sameValue(fieldValName, "[bar]");

// Bare anonymous class expression still gets undefined.
let bareName = "unset";
(@((v, ctx) => { bareName = ctx.name; }) class {});
assert.sameValue(bareName, undefined);

// Member decorators with Symbol keys still receive the raw Symbol.
const symMethod = Symbol("m");
let memberName;
class WithMember {
	@((v, ctx) => { memberName = ctx.name; })
	[symMethod]() {}
}
void WithMember;
assert.sameValue(memberName, symMethod);
