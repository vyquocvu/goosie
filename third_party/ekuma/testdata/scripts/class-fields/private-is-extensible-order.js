// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "PrivateFieldAdd and PrivateMethodOrAccessorAdd check duplicates before IsExtensible and check IsExtensible per distinct PrivateElement"
---*/

function assertThrows(Ctor, fn) {
	let caught = null;
	try {
		fn();
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught instanceof Ctor, true);
}

// 1. Duplicate check must precede IsExtensible for fields, methods, and accessors.
{
	class Base {
		constructor(o) {
			return o;
		}
	}

	function makeThrowOnSecondProxy() {
		let calls = 0;
		const proxy = new Proxy({}, {
			isExtensible(t) {
				calls++;
				if (calls > 1) {
					throw new RangeError("unexpected second isExtensible trap");
				}
				return Reflect.isExtensible(t);
			},
		});
		return {
			proxy,
			get calls() { return calls; },
		};
	}

	class FieldDup extends Base {
		#x = 1;
	}
	{
		const { proxy, calls: _ } = makeThrowOnSecondProxy();
		new FieldDup(proxy);
		assertThrows(TypeError, () => {
			new FieldDup(proxy);
		});
	}

	class MethodDup extends Base {
		#m() { return 1; }
	}
	{
		const p = makeThrowOnSecondProxy();
		new MethodDup(p.proxy);
		assert.sameValue(p.calls, 1);
		assertThrows(TypeError, () => {
			new MethodDup(p.proxy);
		});
		assert.sameValue(p.calls, 1);
	}

	class AccessorDup extends Base {
		get #a() { return 1; }
		set #a(v) {}
	}
	{
		const p = makeThrowOnSecondProxy();
		new AccessorDup(p.proxy);
		assert.sameValue(p.calls, 1);
		assertThrows(TypeError, () => {
			new AccessorDup(p.proxy);
		});
		assert.sameValue(p.calls, 1);
	}
}

// 2. IsExtensible runs once per distinct PrivateElement (paired getter+setter counts as one).
{
	class Base {
		constructor(o) {
			return o;
		}
	}

	class TwoMethods extends Base {
		#m1() { return 1; }
		#m2() { return 2; }
	}
	let calls = 0;
	const p1 = new Proxy({}, {
		isExtensible(t) {
			calls++;
			return Reflect.isExtensible(t);
		},
	});
	new TwoMethods(p1);
	assert.sameValue(calls, 2);

	// Returning false on the 2nd private method must throw TypeError.
	let calls2 = 0;
	const target2 = {};
	const p2 = new Proxy(target2, {
		isExtensible(t) {
			calls2++;
			if (calls2 === 2) {
				Object.preventExtensions(t);
				return false;
			}
			return true;
		},
	});
	assertThrows(TypeError, () => {
		new TwoMethods(p2);
	});
	assert.sameValue(calls2, 2);

	// Combined getter+setter pair is one PrivateElement; a separate method is a second.
	class AccessorAndMethod extends Base {
		get #a() { return 1; }
		set #a(v) {}
		#m() { return 2; }
	}
	let calls3 = 0;
	const p3 = new Proxy({}, {
		isExtensible(t) {
			calls3++;
			return Reflect.isExtensible(t);
		},
	});
	new AccessorAndMethod(p3);
	assert.sameValue(calls3, 2);
}

// 3. Reentrant isExtensible trap adding the same private field throws TypeError cleanly.
{
	class Base {
		constructor(o) {
			return o;
		}
	}
	let reentered = false;
	class ReentrantField extends Base {
		#f = 1;
	}
	const p = new Proxy({}, {
		isExtensible(t) {
			if (!reentered) {
				reentered = true;
				new ReentrantField(p);
			}
			return Reflect.isExtensible(t);
		},
	});
	assertThrows(TypeError, () => {
		new ReentrantField(p);
	});
	assert.sameValue(reentered, true);
}

// 4. Decorated class static private methods/accessors install on original F (not P),
// while static private fields install on replacement P and check IsExtensible per field.
{
	let calls = 0;
	class R { static [Symbol.metadata] = null; }
	const P = new Proxy(R, {
		isExtensible(t) {
			calls++;
			return Reflect.isExtensible(t);
		},
	});
	@(() => P)
	class D {
		static #m1() { return 1; }
		static get #a() { return 2; }
		static set #a(v) {}
		static #m2() { return 3; }
		static #f1 = 10;
		static #f2 = 20;
	}
	assert.sameValue(calls, 2);
}

// 5. Non-adjacent private getter/setter pair installs atomically at the first position
// (ordinary class: getter, then method, then setter).
{
	class Base {
		constructor(o) {
			return o;
		}
	}

	const log = [];
	let stored = "init";
	class NonAdjacent extends Base {
		get #x() {
			log.push("get:" + stored);
			return stored;
		}
		#m() {
			return "m";
		}
		set #x(v) {
			log.push("set:" + v);
			stored = v;
		}
		static read(o) { return o.#x; }
		static write(o, v) { o.#x = v; }
		static callM(o) { return o.#m(); }
	}

	let calls = 0;
	const proxy = new Proxy({}, {
		isExtensible(t) {
			calls++;
			if (calls === 2) {
				NonAdjacent.write(proxy, "trap");
				Object.preventExtensions(t);
				return false;
			}
			return Reflect.isExtensible(t);
		},
	});

	assertThrows(TypeError, () => {
		new NonAdjacent(proxy);
	});
	assert.sameValue(calls, 2);
	assert.sameValue(NonAdjacent.read(proxy), "trap");
	NonAdjacent.write(proxy, "after");
	assert.sameValue(NonAdjacent.read(proxy), "after");
	assert.sameValue(log.join(","), "set:trap,get:trap,set:after,get:after");
	assertThrows(TypeError, () => {
		NonAdjacent.callM(proxy);
	});
}

// 6. Decorated class with opposite declaration order (setter, then method, then getter),
// decorator replacement functions, and initializer order.
{
	class Base {
		constructor(o) {
			return o;
		}
	}

	const log = [];
	const inits = [];
	let stored = "init";

	function wrapSetter(fn, ctx) {
		ctx.addInitializer(() => inits.push("set"));
		return function (v) {
			log.push("wrapped-set:" + v);
			fn.call(this, v);
		};
	}
	function trackMethod(fn, ctx) {
		ctx.addInitializer(() => inits.push("m"));
		return fn;
	}
	function wrapGetter(fn, ctx) {
		ctx.addInitializer(() => inits.push("get"));
		return function () {
			const v = fn.call(this);
			log.push("wrapped-get:" + v);
			return v;
		};
	}

	@((c) => c)
	class DecoratedNonAdjacent extends Base {
		@wrapSetter
		set #x(v) {
			stored = v;
		}
		@trackMethod
		#m() {
			return "m";
		}
		@wrapGetter
		get #x() {
			return stored;
		}
		static read(o) { return o.#x; }
		static write(o, v) { o.#x = v; }
		static callM(o) { return o.#m(); }
	}

	let calls = 0;
	const proxy = new Proxy({}, {
		isExtensible(t) {
			calls++;
			if (calls === 2) {
				assert.sameValue(DecoratedNonAdjacent.read(proxy), "init");
				DecoratedNonAdjacent.write(proxy, "trap");
				Object.preventExtensions(t);
				return false;
			}
			return Reflect.isExtensible(t);
		},
	});

	assertThrows(TypeError, () => {
		new DecoratedNonAdjacent(proxy);
	});
	assert.sameValue(calls, 2);
	assert.sameValue(DecoratedNonAdjacent.read(proxy), "trap");
	DecoratedNonAdjacent.write(proxy, "after");
	assert.sameValue(DecoratedNonAdjacent.read(proxy), "after");
	assert.sameValue(
		log.join(","),
		"wrapped-get:init,wrapped-set:trap,wrapped-get:trap,wrapped-set:after,wrapped-get:after"
	);
	assert.sameValue(inits.length, 0);
	assertThrows(TypeError, () => {
		DecoratedNonAdjacent.callM(proxy);
	});

	// On a normal extensible instance, method initializers run in declaration order.
	const ok = new DecoratedNonAdjacent({});
	assert.sameValue(inits.join(","), "set,m,get");
	assert.sameValue(DecoratedNonAdjacent.callM(ok), "m");
}

// 7. Static non-adjacent private getter/setter (ordinary and decorated) and one-sided accessors.
{
	let sv = 1;
	class StaticOrdinary {
		static get #x() { return sv; }
		static #m() { return 2; }
		static set #x(v) { sv = v; }
		static accessor #a = 10;
		static check() {
			const before = this.#x;
			this.#x = 3;
			const after = this.#x;
			const a0 = this.#a;
			this.#a = 20;
			return [before, after, this.#m(), a0, this.#a];
		}
	}
	assert.sameValue(StaticOrdinary.check().join(","), "1,3,2,10,20");

	let dv = "a";
	@((c) => c)
	class StaticDecorated {
		@((fn) => function (v) { fn.call(this, v + "!"); })
		static set #x(v) { dv = v; }
		static #m() { return "m"; }
		@((fn) => function () { return "[" + fn.call(this) + "]"; })
		static get #x() { return dv; }
		static check() {
			this.#x = "b";
			return this.#x + ":" + this.#m();
		}
	}
	assert.sameValue(StaticDecorated.check(), "[b!]:m");

	class Base {
		constructor(o) { return o; }
	}
	class GetterOnly extends Base {
		get #g() { return 42; }
		static read(o) { return o.#g; }
		static write(o, v) { o.#g = v; }
	}
	class SetterOnly extends Base {
		#val = 0;
		set #s(v) { this.#val = v; }
		static read(o) { return o.#s; }
		static write(o, v) { o.#s = v; }
		static getVal(o) { return o.#val; }
	}

	let gCalls = 0;
	const gp = new Proxy({}, {
		isExtensible(t) {
			gCalls++;
			return Reflect.isExtensible(t);
		},
	});
	new GetterOnly(gp);
	assert.sameValue(gCalls, 1);
	assert.sameValue(GetterOnly.read(gp), 42);
	assertThrows(TypeError, () => GetterOnly.write(gp, 1));
	assertThrows(TypeError, () => new GetterOnly(gp));
	assert.sameValue(gCalls, 1);

	let sCalls = 0;
	const sp = new Proxy({}, {
		isExtensible(t) {
			sCalls++;
			return Reflect.isExtensible(t);
		},
	});
	new SetterOnly(sp);
	assert.sameValue(sCalls, 2);
	SetterOnly.write(sp, 99);
	assert.sameValue(SetterOnly.getVal(sp), 99);
	assertThrows(TypeError, () => SetterOnly.read(sp));
	assertThrows(TypeError, () => new SetterOnly(sp));
	assert.sameValue(sCalls, 2);
}
