// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Operations on a global identifier see the bindings that a has trap of a proxy on the prototype of the global object, the assigned value, or a coercion change during the operation, in sloppy and strict code and at a cold and a warm call site"
flags: [noStrict]
---*/

// Each operation runs in a script of a new realm, as it changes the global bindings and the
// prototype of the global object, so the mode of this script does not matter. Every callback
// moves the interpreter's stack, so that the operation has to find its registers again.
const prelude = `
	const events = [];
	const source = {field: 1};
	let rhs = () => 1;
	let grown = 4096;
	function noop() {}
	function event(name) {
		noop(...Array(grown *= 2));
		events.push(name);
	}
	function declareLexical() { $262.evalScript("let binding = 'lexical';"); }
	function define(value) {
		Object.defineProperty(globalThis, "binding", {value, writable: true, configurable: true});
	}
	function declareUninitialized() {
		try { $262.evalScript("throw 0; let binding;"); } catch {}
	}
	function setProxyPrototype(hooks) {
		const target = {binding: 1};
		let lookups = 0;
		Object.setPrototypeOf(globalThis, new Proxy(target, {
			has(t, k) {
				if (k !== "binding") return Reflect.has(t, k);
				event("has");
				return hooks[lookups++]();
			},
			get(t, k, r) {
				if (k === "binding") event("get");
				return Reflect.get(t, k, r);
			},
			set(t, k, v, r) {
				if (k === "binding") event("set");
				return Reflect.set(t, k, v, r);
			},
			deleteProperty(t, k) {
				if (k === "binding") event("delete");
				return Reflect.deleteProperty(t, k);
			}
		}));
	}
	function completion(f) {
		try { return f(); } catch (e) { return e.constructor.name; }
	}
	function ownState() {
		const d = Object.getOwnPropertyDescriptor(globalThis, "binding");
		return d ? typeof d.value === "object" ? "object" : d.value : "absent";
	}
	function lexicalState() {
		// A var declaration conflicts with a lexical binding, initialized or not.
		if (completion(() => $262.evalScript("var binding;")) !== "SyntaxError") return "absent";
		const value = completion(() => (0, eval)("binding"));
		return value === "ReferenceError" ? "uninitialized" : value;
	}
`;

// observe runs op, statements that use the global identifier binding, in a new realm and returns
// what the operation lets the realm observe. binding is an own property of the global object
// until install runs.
function observe(install, op, strict, warm) {
	// The last store keeps the shape that the caches remember.
	const warmUp = warm ? "operate(); operate(); events.length = 0; globalThis.binding = 0;" : "";
	return $262.createRealm().evalScript(`${prelude}
		function operate() { ${strict ? '"use strict";' : ""} ${op} }
		globalThis.binding = 0;
		${warmUp}
		${install}
		const result = completion(operate);
		({events: events.join(), result, own: ownState(), lexical: lexicalState()});
	`);
}

const remove = 'Reflect.deleteProperty(globalThis, "binding");';
// The lookup reports that the binding does not exist although it has created one.
const missingOwn = remove + "setProxyPrototype([() => { define(2); return false; }]);";
const missingLexical = remove + "setProxyPrototype([() => { declareLexical(); return false; }]);";
// The lookup finds the inherited property and removes it.
const vanishing = remove + "setProxyPrototype([() => { Object.setPrototypeOf(globalThis, null); return true; }]);";
// The lookup finds the inherited property and creates another binding.
const foundOwn = remove + "setProxyPrototype([() => { define(2); return true; }]);";
const foundUninitialized = remove + "setProxyPrototype([() => { declareUninitialized(); return true; }]);";
// The second lookup creates the lexical binding, after the operation has selected the property.
const lateLexical = remove + "setProxyPrototype([() => true, () => { declareLexical(); return true; }]);";
// The assigned value creates the lexical binding after the target is resolved.
const valueLexical = 'rhs = () => { event("rhs"); declareLexical(); return 3; };';
// The coercion of the old value creates the lexical binding.
const coercion = 'globalThis.binding = {valueOf() { event("valueOf"); declareLexical(); return 4; }};';

// strict is the outcome in strict code when it differs from want, and sloppyOnly marks an
// operation that strict code cannot express.
const cases = [
	{
		name: "read/missing property is created",
		install: missingOwn,
		op: "return binding;",
		want: {events: "has", result: "ReferenceError", own: 2, lexical: "absent"},
	},
	{
		name: "read/found property is shadowed by an own one",
		install: foundOwn,
		op: "return binding;",
		want: {events: "has", result: 2, own: 2, lexical: "absent"},
	},
	{
		name: "read/found property vanishes",
		install: vanishing,
		op: "return binding;",
		want: {events: "has", result: undefined, own: "absent", lexical: "absent"},
		strict: {events: "has", result: "ReferenceError", own: "absent", lexical: "absent"},
	},
	{
		name: "read/lexical created by the second lookup",
		install: lateLexical,
		op: "return binding;",
		want: {events: "has,has,get", result: 1, own: "absent", lexical: "lexical"},
	},
	{
		name: "typeof/missing property is created",
		install: missingOwn,
		op: "return typeof binding;",
		want: {events: "has", result: "undefined", own: 2, lexical: "absent"},
	},
	{
		name: "typeof/found property vanishes",
		install: vanishing,
		op: "return typeof binding;",
		want: {events: "has", result: "undefined", own: "absent", lexical: "absent"},
		strict: {events: "has", result: "ReferenceError", own: "absent", lexical: "absent"},
	},
	{
		name: "typeof/uninitialized lexical is created",
		install: foundUninitialized,
		op: "return typeof binding;",
		want: {events: "has", result: "ReferenceError", own: "absent", lexical: "uninitialized"},
	},
	{
		name: "assign/missing property is created",
		install: missingOwn,
		op: "return binding = 3;",
		want: {events: "has", result: 3, own: 3, lexical: "absent"},
		strict: {events: "has", result: "ReferenceError", own: 2, lexical: "absent"},
	},
	{
		name: "assign/missing lexical is created",
		install: missingLexical,
		op: "return binding = 3;",
		want: {events: "has,set", result: 3, own: 3, lexical: "lexical"},
		strict: {events: "has", result: "ReferenceError", own: "absent", lexical: "lexical"},
	},
	{
		name: "assign/found property vanishes",
		install: vanishing,
		op: "return binding = 3;",
		want: {events: "has", result: 3, own: 3, lexical: "absent"},
		strict: {events: "has", result: "ReferenceError", own: "absent", lexical: "absent"},
	},
	{
		name: "assign/lexical created by the second lookup",
		install: lateLexical,
		op: "return binding = 3;",
		want: {events: "has,has,set", result: 3, own: 3, lexical: "lexical"},
	},
	{
		name: "assign/value creates a lexical",
		install: valueLexical,
		op: "return binding = rhs();",
		want: {events: "rhs", result: 3, own: 0, lexical: 3},
	},
	{
		name: "destructure/missing property is created",
		install: missingOwn,
		op: '({field: binding} = source); return "done";',
		want: {events: "has", result: "done", own: 1, lexical: "absent"},
		strict: {events: "has", result: "ReferenceError", own: 2, lexical: "absent"},
	},
	{
		name: "update/coercion creates a lexical",
		install: coercion,
		op: "return binding++;",
		want: {events: "valueOf", result: 4, own: "object", lexical: 5},
	},
	{
		name: "delete/missing property is created",
		install: missingOwn,
		op: "return delete binding;",
		want: {events: "has", result: true, own: 2, lexical: "absent"},
		sloppyOnly: true,
	},
	{
		name: "delete/missing lexical is created",
		install: missingLexical,
		op: "return delete binding;",
		want: {events: "has", result: true, own: "absent", lexical: "lexical"},
		sloppyOnly: true,
	},
	{
		name: "delete/found property is shadowed by an own one",
		install: foundOwn,
		op: "return delete binding;",
		want: {events: "has", result: true, own: "absent", lexical: "absent"},
		sloppyOnly: true,
	},
	{
		name: "with/value creates a missing lexical",
		install: remove + valueLexical,
		op: "with (source) { return binding = rhs(); }",
		want: {events: "rhs", result: 3, own: 3, lexical: "lexical"},
		sloppyOnly: true,
	},
	{
		name: "with/delete of a missing property that is created",
		install: missingOwn,
		op: "with (source) { return delete binding; }",
		want: {events: "has", result: true, own: 2, lexical: "absent"},
		sloppyOnly: true,
	},
];

for (const c of cases) {
	for (const strict of c.sloppyOnly ? [false] : [false, true]) {
		const want = strict && c.strict ? c.strict : c.want;
		// A delete has no inline cache.
		for (const warm of c.op.includes("delete binding") ? [false] : [false, true]) {
			const got = observe(c.install, c.op, strict, warm);
			const label = `${c.name} (${strict ? "strict" : "sloppy"}, ${warm ? "warm" : "cold"})`;
			assert.sameValue(got.events, want.events, label + ": events");
			assert.sameValue(got.result, want.result, label + ": result");
			assert.sameValue(got.own, want.own, label + ": own property");
			assert.sameValue(got.lexical, want.lexical, label + ": lexical binding");
		}
	}
}
