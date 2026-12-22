// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Body eval shares expression-free parameters without mapping arguments"
flags: [noStrict]
---*/

function rest(x, ...tail) {
	const read = () => x;
	eval("var x = 2");
	assert.sameValue(read(), 2);
	assert.sameValue(delete x, false);
	assert.sameValue(arguments[0], 1);
	assert.sameValue(rest.arguments[0], 1);
}
rest(1);

const arrow = ({x}) => {
	eval("var x");
	return x;
};
assert.sameValue(arrow({x: 1}), 1);

const obj = {
	method(...args) {
		const read = () => args;
		eval("var args = 4");
		return read();
	}
};
assert.sameValue(obj.method(), 4);

let read;
function separate({[(read = () => x, "x")]: x}) {
	eval("var x = 5");
	return x;
}
assert.sameValue(separate({x: 1}), 5);
assert.sameValue(read(), 1);
