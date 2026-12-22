// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Decorator context.name for unnamed class expressions, context/access key order, and builtin function names"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

let unnamedInfo;
(@((v, ctx) => {
	unnamedInfo = {
		type: typeof ctx.name,
		val: ctx.name,
		keys: Object.keys(ctx),
		addInitName: ctx.addInitializer.name,
	};
}) class {});
assert.sameValue(unnamedInfo.type, "undefined");
assert.sameValue(unnamedInfo.val, undefined);
assertArray(unnamedInfo.keys, ["kind", "name", "addInitializer", "metadata"]);
assert.sameValue(unnamedInfo.addInitName, "addInitializer");

// An anonymous class named after an empty-string property key gets ctx.name === "".
let emptyKeyName;
const obj = { "": @((v, ctx) => { emptyKeyName = ctx.name; }) class {} };
void obj;
assert.sameValue(emptyKeyName, "");

// Member decorator context / access key order and function names.
const seen = {};
class C {
	@((v, ctx) => {
		seen.field = {
			ctxKeys: Object.keys(ctx),
			accessKeys: Object.keys(ctx.access),
			addInitName: ctx.addInitializer.name,
			hasName: ctx.access.has.name,
			getName: ctx.access.get.name,
			setName: ctx.access.set.name,
		};
	})
	f = 1;

	@((v, ctx) => {
		seen.method = {
			ctxKeys: Object.keys(ctx),
			accessKeys: Object.keys(ctx.access),
		};
	})
	m() {}

	@((v, ctx) => {
		seen.setter = {
			ctxKeys: Object.keys(ctx),
			accessKeys: Object.keys(ctx.access),
		};
	})
	set s(v) {}
}
void C;

const memberCtxKeys = ["kind", "name", "static", "private", "access", "addInitializer", "metadata"];
assertArray(seen.field.ctxKeys, memberCtxKeys);
assertArray(seen.field.accessKeys, ["has", "get", "set"]);
assert.sameValue(seen.field.addInitName, "addInitializer");
assert.sameValue(seen.field.hasName, "has");
assert.sameValue(seen.field.getName, "");
assert.sameValue(seen.field.setName, "");

assertArray(seen.method.ctxKeys, memberCtxKeys);
assertArray(seen.method.accessKeys, ["has", "get"]);

assertArray(seen.setter.ctxKeys, memberCtxKeys);
assertArray(seen.setter.accessKeys, ["has", "set"]);
