// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "ClassDecoratorContext.name is always a canonical string for computed and literal numeric property keys"
---*/

const out = [];
const dec = (cls, context) => {
	out.push([typeof context.name, context.name, cls.name]);
};

const o = {
	[0]: @dec class {},
	0: @dec class {},
	[42]: @dec class {},
	[1.5]: @dec class {},
};
void o;

assert.sameValue(out.length, 4);
assert.sameValue(out[0][0], "string");
assert.sameValue(out[0][1], "0");
assert.sameValue(out[0][2], "0");
assert.sameValue(out[1][0], "string");
assert.sameValue(out[1][1], "0");
assert.sameValue(out[1][2], "0");
assert.sameValue(out[2][0], "string");
assert.sameValue(out[2][1], "42");
assert.sameValue(out[2][2], "42");
assert.sameValue(out[3][0], "string");
assert.sameValue(out[3][1], "1.5");
assert.sameValue(out[3][2], "1.5");

// Computed class field initializer with a numeric key.
let fieldNameType;
let fieldName;
class Outer {
	[0] = @((cls, context) => {
		fieldNameType = typeof context.name;
		fieldName = context.name;
	}) class {};
}
new Outer();
assert.sameValue(fieldNameType, "string");
assert.sameValue(fieldName, "0");

// Member decorator with a computed numeric key also receives a string name.
let memberNameType;
let memberName;
class WithMember {
	@((v, context) => {
		memberNameType = typeof context.name;
		memberName = context.name;
	})
	[0]() {}
}
void WithMember;
assert.sameValue(memberNameType, "string");
assert.sameValue(memberName, "0");
