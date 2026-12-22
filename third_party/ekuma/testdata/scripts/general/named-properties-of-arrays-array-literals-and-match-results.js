// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Named properties added to an array, to arrays that a literal of constants made, and to RegExp match results keep their values"
---*/

// Named properties on an array (whose length field stores array length, not slot counts).
const a = [1, 2, 3];
a.x = 10;
a.y = 20;
a.z = 30;
a.push(4);
delete a.y;
assert.sameValue(a.length, 4, "the length");
assert.sameValue(a[3], 4, "the pushed element");
assert.sameValue(a.x, 10, "the first property");
assert.sameValue("y" in a, false, "the deleted property");
assert.sameValue(a.z, 30, "the last property");

// Repeated cached property additions on constant array literals and RegExp match arrays.
function addPropsToLit() {
	const r = ["ab", "a"];
	r.index = 0;
	r.groups = { a: "b" };
	return r.groups.a;
}
function addPropsToMatch() {
	const m = /(a)b/.exec("ab");
	m.extra1 = 11;
	m.extra2 = 22;
	return m.index + m.extra1 + m.extra2;
}
for (let i = 0; i < 4; i++) {
	assert.sameValue(addPropsToLit(), "b", "the properties added to an array of a literal");
	assert.sameValue(addPropsToMatch(), 33, "the properties added to a match result");
}
