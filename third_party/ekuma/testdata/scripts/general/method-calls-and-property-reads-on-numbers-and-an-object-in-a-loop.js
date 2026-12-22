// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A loop that calls a method of its argument and reads a property of it gets the ones of Object.prototype for numbers and the own ones for an object, in turn"
---*/

Object.prototype.quietData = ":inherited;";
Object.prototype.quietProbe = function() { "use strict"; return typeof this; };
const boxed = {
	quietData: ":own;",
	quietProbe() { return this === boxed ? "object" : "wrong receiver"; }
};
function probe(x) {
	let result = "";
	const map = new Map();
	for (let i = 0; i < 3; ++i) {
		map.set(i, i);
		result = result + x.quietProbe() + x.quietData;
	}
	return result;
}
assert.sameValue(probe(123), "number:inherited;number:inherited;number:inherited;", "a number");
assert.sameValue(probe(boxed), "object:own;object:own;object:own;", "an object");
assert.sameValue(probe(456), "number:inherited;number:inherited;number:inherited;", "a number after an object");
