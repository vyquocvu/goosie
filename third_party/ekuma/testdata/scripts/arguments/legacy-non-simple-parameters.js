// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The arguments property preserves the caller's values for non-simple parameters"
flags: [noStrict]
---*/

function inspect(fn) {
	return fn.arguments;
}

function defaults(a, b = 2, c = inspect(defaults)) {
	assert.sameValue(c.length, 2);
	assert.sameValue(c[1], undefined);
	assert.sameValue(b, 2);
	a = 3;
	b = 4;
	assert.sameValue(arguments[0], 1);
	arguments[0] = 5;
	assert.sameValue(defaults.arguments[0], 1);
	assert.sameValue(inspect(defaults)[1], undefined);
}
defaults(1, undefined);

function capture(read = () => a, a = 2) {
	a = 3;
	assert.sameValue(read(), 3);
	return capture.arguments[1];
}
assert.sameValue(capture(undefined, undefined), undefined);
assert.sameValue(capture(undefined, 1), 1);

function rest(a, ...tail) {
	a = 3;
	tail[0] = 4;
	return rest.arguments;
}
const args = rest(1, 2);
assert.sameValue(args[0], 1);
assert.sameValue(args[1], 2);

function patterns(a, {x}, [y] = [1]) {
	a = x + y;
	assert.sameValue(patterns.arguments[0], 1);
	assert.sameValue(patterns.arguments[1], obj);
	assert.sameValue(patterns.arguments[2], undefined);
}
const obj = {x: 2};
patterns(1, obj, undefined);

function redeclare(a = 2, b = 3) {
	var a;
	assert.sameValue(a, 2);
	{ function b() {} }
	assert.sameValue(b, 3);
	assert.sameValue(redeclare.arguments[0], undefined);
}
redeclare(undefined);

function dynamic(a, b = eval("a = 3; dynamic.arguments[0]")) {
	assert.sameValue(b, 1);
	assert.sameValue(a, 3);
	eval("b = 4");
	assert.sameValue(b, 4);
	assert.sameValue(dynamic.arguments[1], undefined);
}
dynamic(1, undefined);
