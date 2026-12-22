// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array keys are visited at the first object that still has them"
---*/

function keys(o, visit) {
	var ks = [];
	for (var k in o) {
		ks.push(k);
		visit?.(k);
	}
	return ks.join();
}
function array(proto) {
	return Object.setPrototypeOf(Object.assign([10, 11, 12, 13], { a: 1, b: 2 }), proto);
}
var proto = () => Object.setPrototypeOf({ 0: 0, 2: 0, 5: 0, a: 0, b: 0, c: 0 }, { 2: 0, 3: 0, 5: 0, 7: 0, b: 0, d: 0 });
var hidden = array(proto());
Object.defineProperty(hidden, "c", { value: 1, enumerable: false });
var removed = array(proto()), cut = array(proto());
assert.sameValue(keys(hidden), "0,1,2,3,a,b,5,7,d");

// Keys removed before their turn can be visited on the first prototype that has them.
assert.sameValue(keys(removed, k => {
	if (k === "0") {
		delete removed[2];
		delete removed[3];
		delete removed.b;
	}
}), "0,1,a,2,5,b,c,3,7,d");
assert.sameValue(keys(cut, k => {
	if (k === "1") cut.length = 2;
}), "0,1,a,b,2,5,c,3,7,d");
