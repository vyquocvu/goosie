// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A decorator's addInitializer throws after the decorator has thrown"
---*/

let savedClass, classErr = "";
try {
	@((v, ctx) => { savedClass = ctx.addInitializer; throw 1; })
	class E {}
} catch {}
try {
	savedClass(() => {});
} catch (e) {
	classErr = e.name;
}

let savedElem, elemErr = "";
try {
	class F {
		@((v, ctx) => { savedElem = ctx.addInitializer; throw 1; })
		m() {}
	}
} catch {}
try {
	savedElem(() => {});
} catch (e) {
	elemErr = e.name;
}

assert.sameValue(classErr, "TypeError");
assert.sameValue(elemErr, "TypeError");
