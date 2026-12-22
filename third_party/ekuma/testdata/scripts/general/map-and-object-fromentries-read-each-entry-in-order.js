// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "new Map and Object.fromEntries read the key and then the value of each entry, through holes, Array.prototype, getters and proxies, and throw a TypeError for an entry that is not an object"
---*/

function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}

{
	const pairs = [["a", 1], ["b", 2], [3, 4], [5, "five"]];
	const m = new Map(pairs);
	assert.sameValue(m.size, 4);
	assert.sameValue(m.get("a"), 1);
	assert.sameValue(m.get("b"), 2);
	assert.sameValue(m.get(3), 4);
	assert.sameValue(m.get(5), "five");
	const o = Object.fromEntries(pairs);
	assert.sameValue(o.a, 1);
	assert.sameValue(o.b, 2);
	assert.sameValue(o[3], 4);
	assert.sameValue(o[5], "five");
}

{
	const m = new Map([[, "v0"], ["k1", ], [, ]]);
	assert.sameValue(m.size, 2);
	assert.sameValue(m.has(undefined), true);
	assert.sameValue(m.get(undefined), undefined);
	assert.sameValue(m.has("k1"), true);
	assert.sameValue(m.get("k1"), undefined);
	Array.prototype[0] = "protoKey";
	Array.prototype[1] = "protoVal";
	try {
		const m2 = new Map([[, "v0"], ["k1", ]]);
		assert.sameValue(m2.get("protoKey"), "v0");
		assert.sameValue(m2.get("k1"), "protoVal");
		const o2 = Object.fromEntries([[, "v0"], ["k1", ]]);
		assert.sameValue(o2.protoKey, "v0");
		assert.sameValue(o2.k1, "protoVal");
	} finally {
		delete Array.prototype[0];
		delete Array.prototype[1];
	}
}

// A getter of the key stores a new value before the value is read.
{
	const log = [];
	const entryWithGetter = (tag) => {
		const e = {};
		Object.defineProperty(e, "0", {
			get() {
				log.push(tag + ":0");
				e[1] = tag + ":mutated";
				return tag + ":key";
			},
		});
		e[1] = "initial";
		return e;
	};
	const m = new Map([entryWithGetter("m")]);
	assert.sameValue(m.get("m:key"), "m:mutated");
	const o = Object.fromEntries([entryWithGetter("o")]);
	assert.sameValue(o["o:key"], "o:mutated");
	assert.sameValue(log.join(), "m:0,o:0");
}

{
	const traps = [];
	const entryProxy = (k, v) => new Proxy([k, v], {
		get(target, prop, receiver) {
			traps.push(String(prop));
			return Reflect.get(target, prop, receiver);
		},
	});
	const m = new Map([entryProxy("pk", "pv")]);
	const o = Object.fromEntries([entryProxy("ok", "ov")]);
	assert.sameValue(m.get("pk"), "pv");
	assert.sameValue(o.ok, "ov");
	assert.sameValue(traps.join(), "0,1,0,1");
}

assert.sameValue(thrown(() => new Map([42])), TypeError);
assert.sameValue(thrown(() => Object.fromEntries(["not-an-object"])), TypeError);
