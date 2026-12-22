// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "parent Symbol.metadata inheritance and primitive TypeError validation"
---*/

function noop() {}

// Null and undefined parent metadata produce a null-prototype metadata object.
for (const parent of [null, undefined]) {
	class Base {}
	Object.defineProperty(Base, Symbol.metadata, { value: parent, configurable: true });
	let ctxMeta;
	@((v, ctx) => { ctxMeta = ctx.metadata; })
	class Sub extends Base {}
	assert.sameValue(Object.getPrototypeOf(Sub[Symbol.metadata]), null);
	assert.sameValue(Sub[Symbol.metadata], ctxMeta);
}

// Object parent metadata becomes the prototype of the subclass metadata object.
for (const parent of [{ a: 1 }, Object.create(null), () => {}]) {
	class Base {}
	Object.defineProperty(Base, Symbol.metadata, { value: parent, configurable: true });
	let ctxProto;
	@((v, ctx) => { ctxProto = Object.getPrototypeOf(ctx.metadata); })
	class Sub extends Base {
		@noop m() {}
	}
	assert.sameValue(Object.getPrototypeOf(Sub[Symbol.metadata]), parent);
	assert.sameValue(ctxProto, parent);
}

// Non-nullish primitive parent metadata throws TypeError before any decorators run.
for (const parent of [42, "str", true, false, Symbol(), 1n]) {
	class Base {}
	Object.defineProperty(Base, Symbol.metadata, { value: parent, configurable: true });

	let classDecoratorRan = false;
	let methodDecoratorRan = false;
	let fieldDecoratorRan = false;
	let caught = null;
	try {
		@(() => { classDecoratorRan = true; })
		class Sub extends Base {
			@(() => { fieldDecoratorRan = true; }) f = 1;
			@(() => { methodDecoratorRan = true; }) m() {}
		}
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught instanceof TypeError, true);
	assert.sameValue(classDecoratorRan, false);
	assert.sameValue(methodDecoratorRan, false);
	assert.sameValue(fieldDecoratorRan, false);
}
