// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Error.prototype.stack setter accepts any value and enforces SetterThatIgnoresPrototypeProperties"
---*/

var desc = Object.getOwnPropertyDescriptor(Error.prototype, "stack");
assert.sameValue(typeof desc.get, "function");
assert.sameValue(typeof desc.set, "function");
var setStack = desc.set;

// Setting err.stack to any ECMAScript value stores it as an own data property.
var sym = Symbol("stack");
var obj = { custom: 1 };
var values = [undefined, null, 0, 42, NaN, true, false, sym, obj, "custom stack"];

for (var i = 0; i < values.length; i++) {
	var err = new Error("m");
	var v = values[i];
	err.stack = v;
	assert.sameValue(err.stack, v);
	var own = Object.getOwnPropertyDescriptor(err, "stack");
	assert.sameValue(own.value, v);
	assert.sameValue(own.writable, true);
	assert.sameValue(own.enumerable, true);
	assert.sameValue(own.configurable, true);
}

// Re-assigning an already-set own stack property updates it.
var err2 = new Error("m2");
err2.stack = 123;
assert.sameValue(err2.stack, 123);
err2.stack = null;
assert.sameValue(err2.stack, null);

// Assigning on Object.create(err) creates an own property on the derived object without mutating err.
var baseErr = new Error("base");
var origStack = baseErr.stack;
var child = Object.create(baseErr);
child.stack = obj;
assert.sameValue(child.stack, obj);
assert.sameValue(Object.prototype.hasOwnProperty.call(child, "stack"), true);
assert.sameValue(Object.prototype.hasOwnProperty.call(baseErr, "stack"), false);
assert.sameValue(baseErr.stack, origStack);

function assertThrowsTypeError(fn) {
	var threw = false;
	try {
		fn();
	} catch (e) {
		threw = e instanceof TypeError;
	}
	assert.sameValue(threw, true);
}

// Calling the setter on non-object receivers throws TypeError.
var primitives = [undefined, null, 42, "str", true, Symbol("s")];
for (var j = 0; j < primitives.length; j++) {
	assertThrowsTypeError(function() {
		setStack.call(primitives[j], "x");
	});
	assertThrowsTypeError(function() {
		setStack.call(primitives[j], 123);
	});
}

// Assigning directly to Error.prototype throws TypeError.
assertThrowsTypeError(function() {
	setStack.call(Error.prototype, "x");
});
assertThrowsTypeError(function() {
	setStack.call(Error.prototype, 123);
});

// Assigning to a non-extensible receiver without an own stack property throws TypeError.
var sealed = Object.preventExtensions(Object.create(Error.prototype));
assertThrowsTypeError(function() {
	setStack.call(sealed, 123);
});

// Assigning to a receiver with a non-writable own stack property throws TypeError.
var ro = Object.create(Error.prototype);
Object.defineProperty(ro, "stack", { value: "fixed", writable: false, configurable: true });
assertThrowsTypeError(function() {
	setStack.call(ro, 123);
});
assert.sameValue(ro.stack, "fixed");
