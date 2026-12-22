// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Lexical conflicts precede global declaration capability checks"
flags: [noStrict, noRepeat]
noRepeatReason: "The script and direct eval require a global lexical binding and global var environment."
---*/

function expectSyntaxError(run) {
	try {
		run();
		throw new Test262Error("declaration succeeded");
	} catch (e) {
		assert.sameValue(e.constructor, SyntaxError);
	}
}

let taken;
expectSyntaxError(() => $262.evalScript("function NaN() {} var taken;"));
expectSyntaxError(() => $262.evalScript("function taken() {} function NaN() {}"));
expectSyntaxError(() => $262.evalScript("function NaN() {} let Infinity;"));
expectSyntaxError(() => (0, eval)("function NaN() {} var taken;"));

Object.preventExtensions(globalThis);
try {
	eval("var fresh; var taken;");
	throw new Test262Error("eval succeeded");
} catch (e) {
	assert.sameValue(e.constructor, SyntaxError);
}
