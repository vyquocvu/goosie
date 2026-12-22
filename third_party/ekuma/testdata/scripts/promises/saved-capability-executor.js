// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Saved capability executors remember which arguments were defined"
---*/

function expectTypeError(f) {
	try {
		f();
	} catch (e) {
		assert.sameValue(e instanceof TypeError, true);
		return;
	}
	throw new Test262Error("expected TypeError");
}

let saved;
function C(executor) {
	saved = executor;
	executor(() => {}, () => {});
}
Promise.withResolvers.call(C);
expectTypeError(() => saved());

function Incomplete(executor) { saved = executor; }
expectTypeError(() => Promise.withResolvers.call(Incomplete));
saved(undefined, undefined);
saved(undefined, null);
expectTypeError(() => saved());
