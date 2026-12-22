// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Changes of every kind to arrays that a literal of constants made leave the next array of the literal unchanged"
---*/

function makeLit() {
	return [10, 20, 30];
}
const wm = new WeakMap();
function checkFresh(label) {
	const fresh = makeLit();
	assert.sameValue(fresh.length, 3, "the length after " + label);
	assert.sameValue(fresh[0], 10, "element 0 after " + label);
	assert.sameValue(fresh[1], 20, "element 1 after " + label);
	assert.sameValue(fresh[2], 30, "element 2 after " + label);
	assert.sameValue("extra" in fresh, false, "a named property after " + label);
	assert.sameValue(wm.has(fresh), false, "a WeakMap entry after " + label);
}

// Populate template on first call, then mutate separate instances in every way.
checkFresh("init");

{
	const a = makeLit();
	a[0] = 99;
	assert.sameValue(a[0], 99, "index");
	checkFresh("index");
}
{
	const a = makeLit();
	a.push(40);
	assert.sameValue(a.length, 4, "push: length");
	assert.sameValue(a[3], 40, "push: element");
	checkFresh("push");
}
{
	const a = makeLit();
	assert.sameValue(a.pop(), 30, "pop: result");
	assert.sameValue(a.length, 2, "pop: length");
	checkFresh("pop");
}
{
	const a = makeLit();
	assert.sameValue(a.shift(), 10, "shift: result");
	assert.sameValue(a.length, 2, "shift: length");
	assert.sameValue(a[0], 20, "shift: element");
	checkFresh("shift");
}
{
	const a = makeLit();
	a.unshift(5);
	assert.sameValue(a.length, 4, "unshift: length");
	assert.sameValue(a[0], 5, "unshift: element 0");
	assert.sameValue(a[1], 10, "unshift: element 1");
	checkFresh("unshift");
}
{
	const a = makeLit();
	a.unshift();
	assert.sameValue(a.length, 3, "unshift0: length");
	assert.sameValue(a[0], 10, "unshift0: element");
	checkFresh("unshift0");
}
{
	const a = makeLit();
	a.splice(1, 1, 21, 22);
	assert.sameValue(a.join(","), "10,21,22,30", "splice");
	checkFresh("splice");
}
{
	const a = makeLit();
	a.length = 1;
	assert.sameValue(a.length, 1, "trunc: length");
	assert.sameValue(a[1], undefined, "trunc: element");
	checkFresh("trunc");
}
{
	const a = makeLit();
	a.length = 5;
	assert.sameValue(a.length, 5, "grow: length");
	assert.sameValue(3 in a, false, "grow: element");
	checkFresh("grow");
}
{
	const a = makeLit();
	delete a[1];
	assert.sameValue(1 in a, false, "delete: deleted element");
	assert.sameValue(a[0], 10, "delete: element 0");
	assert.sameValue(a[2], 30, "delete: element 2");
	checkFresh("delete");
}
{
	const a = makeLit();
	a.extra = 7;
	assert.sameValue(a.extra, 7, "named: property");
	assert.sameValue(a[0], 10, "named: element");
	checkFresh("named");
}
{
	const a = makeLit();
	wm.set(a, 123);
	assert.sameValue(wm.get(a), 123, "weakmap");
	checkFresh("weakmap");
}
{
	const a = makeLit();
	Object.freeze(a);
	assert.sameValue(Object.isFrozen(a), true, "freeze: isFrozen");
	assert.sameValue(a[2], 30, "freeze: element");
	checkFresh("freeze");
}
{
	const a = makeLit();
	a.push(...[40, 50]);
	assert.sameValue(a.join(","), "10,20,30,40,50", "append");
	checkFresh("append");
}
