// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "parent metadata"
flags: [noStrict]
---*/

// The parent metadata is read with Get once all elements are evaluated, before the
// first decorator applies. Objects become the prototype, null and undefined give a
// null prototype, and other primitive values throw a TypeError before any decorator runs.
var log = [];
function dec(name) {
	log.push("eval " + name);
	return (v, c) => { log.push(name + " " + Object.getPrototypeOf(c.metadata)?.p); };
}
class P {
	static get [Symbol.metadata]() { log.push("get " + (this === P)); return { p: 1 }; }
}
@dec("c")
class C extends P {
	@dec("f") f;
	[(log.push("key"), "k")]() {}
	@dec("m") m() {}
}
var out = [log.join()];
for (var parent of [undefined, null]) {
	class Q { static [Symbol.metadata] = parent; }
	class R extends Q { @(() => {}) m() {} }
	out.push(Object.getPrototypeOf(R[Symbol.metadata]));
}
for (var parent of [1, "s", true, Symbol(), 1n]) {
	var called = false;
	class Q { static [Symbol.metadata] = parent; }
	try {
		class R extends Q { @(() => { called = true; }) m() {} }
		out.push("none");
	} catch (e) {
		out.push(e.constructor.name + ":" + called);
	}
}
@(() => {}) class N extends null {}
out.push(Object.getPrototypeOf(N[Symbol.metadata]));
assert.sameValue(
	String(out.join(";")),
	"eval c,eval f,key,eval m,get true,m 1,f 1,c 1;;;TypeError:false;TypeError:false;TypeError:false;TypeError:false;TypeError:false;",
);
