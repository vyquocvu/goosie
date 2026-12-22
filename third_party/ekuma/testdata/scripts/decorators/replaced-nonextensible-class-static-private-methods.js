// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Static private methods install on the original constructor before class replacement, while static private fields check [[IsExtensible]] on the replacement class"
---*/

// Static private methods are installed on the original constructor F before the class
// decorator returns R, so a non-extensible replacement class does not throw for them.
class RMethod { static [Symbol.metadata] = null; }
Object.preventExtensions(RMethod);
let origM;
@((v) => { origM = v; return RMethod; })
class CMethod {
	static #m() { return 42; }
	static get #g() { return 77; }
	static {
		assert.sameValue(origM.#m(), 42);
		assert.sameValue(origM.#g, 77);
	}
}
assert.sameValue(CMethod, RMethod);

// Static private fields still install on the replacement class and check [[IsExtensible]].
class R { static [Symbol.metadata] = null; }
Object.preventExtensions(R);

let err = "";
try {
	@(() => R)
	class C {
		static #f = 42;
	}
} catch (e) {
	err = e.name;
}
assert.sameValue(err, "TypeError");

// Proxy isExtensible trap is invoked when adding static private fields to a replacement class.
let trapped = false;
class R2 { static [Symbol.metadata] = null; }
const P = new Proxy(R2, {
	isExtensible(t) {
		trapped = true;
		return Reflect.isExtensible(t);
	},
});
@(() => P)
class D {
	static #f = 1;
}
assert.sameValue(trapped, true);
