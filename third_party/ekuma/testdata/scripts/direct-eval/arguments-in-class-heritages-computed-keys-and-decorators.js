// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A direct eval in a class heritage, computed key, or decorator reads the arguments object of the enclosing function"
flags: [noStrict]
---*/

function f1(a) {
	let v;
	class C extends (v = eval("arguments[0]"), Object) {}
	return v;
}
assert.sameValue(f1(42), 42, "an element read in a heritage");

function f2(a) {
	class C { [eval("arguments")]() { return "ok"; } }
	return new C()["[object Arguments]"]();
}
assert.sameValue(f2(42), "ok", "a computed key");

function f3(a) {
	let got;
	class C extends (got = eval("arguments"), Object) {}
	return got;
}
const got3 = f3(42);
assert.sameValue(typeof got3, "object", "the type of the object in a heritage");
assert.sameValue(got3.length, 1, "the length of the object in a heritage");
assert.sameValue(got3[0], 42, "the element of the object in a heritage");

function f4(a) {
	class C extends (eval("arguments[0] = 99"), Object) {}
	return a;
}
assert.sameValue(f4(42), 99, "an element store in a heritage");

function f5(a) {
	let res;
	class C {
		@eval("res = arguments[0], () => {}")
		m() {}
	}
	return res;
}
assert.sameValue(f5(42), 42, "a decorator");

function f6(a) {
	let err = "no-throw";
	{
		try {
			eval("arguments");
		} catch (e) {
			err = e.name;
		}
		let arguments = 1;
	}
	return err;
}
assert.sameValue(f6(42), "ReferenceError", "a block declaring arguments later");

function f7(a) {
	let err = "no-throw";
	{
		try {
			class C extends (eval("arguments"), Object) {}
		} catch (e) {
			err = e.name;
		}
		let arguments = 1;
	}
	return err;
}
assert.sameValue(f7(42), "ReferenceError", "a heritage in a block declaring arguments later");
