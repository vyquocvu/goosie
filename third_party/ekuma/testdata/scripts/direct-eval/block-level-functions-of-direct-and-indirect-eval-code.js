// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Block-level functions of direct eval code in a function and of indirect eval code are hoisted over var declarations but not over a lexical declaration of the caller"
flags: [noStrict]
---*/

function runDirect() {
	let blocked = "outer";
	var existing = "var";
	eval("var existing = 'v'; { function existing() { return 1; } } { function hoisted() { return 2; } } { function blocked() { return 3; } }");
	assert.sameValue(typeof existing, "function");
	assert.sameValue(typeof hoisted, "function");
	assert.sameValue(hoisted(), 2);
	assert.sameValue(blocked, "outer");
}
(0, eval)("var gvar = 1; { function gvar() { return 10; } } { function ghoist() { return 20; } }");
runDirect();
assert.sameValue(typeof gvar, "function");
assert.sameValue(gvar(), 10);
assert.sameValue(typeof ghoist, "function");
assert.sameValue(ghoist(), 20);
