// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Proxy traps on either side of a ShadowRealm boundary get no objects through which they can reach the global object of the other side"
---*/

const sr = new ShadowRealm();
globalThis.OUTER_SECRET = "OUTER";
sr.evaluate('globalThis.INNER_SECRET = "INNER";');

const p = sr.evaluate(`
	new Proxy(() => {}, {
		apply(t, th, args) {
			return args.constructor.constructor("return globalThis.OUTER_SECRET")();
		}
	});
`);
assert.sameValue(String(p()), "undefined", "the arguments of an inner apply trap");

const f = sr.evaluate("x => 1");
let leaked;
const outerProxy = new Proxy(() => {}, {
	getOwnPropertyDescriptor: new Proxy(() => {}, {
		apply(t, th, args) {
			leaked = args;
			return undefined;
		}
	})
});
f(outerProxy);
assert.sameValue(String(leaked.constructor.constructor("return globalThis.INNER_SECRET")()), "undefined", "the arguments of a nested trap of an outer proxy argument");

sr.evaluate(`
	globalThis.probe = "none";
	new Proxy(() => {}, {
		getOwnPropertyDescriptor: new Proxy(() => {}, {
			apply(t, th, args) {
				globalThis.probe = String(args.constructor.constructor("return globalThis.OUTER_SECRET")());
				return undefined;
			}
		})
	});
`);
assert.sameValue(sr.evaluate("globalThis.probe"), "undefined", "the arguments of a nested trap of an inner proxy that evaluate returns");

const retFn = sr.evaluate(`
	globalThis.retProbe = "none";
	() => new Proxy(() => {}, {
		getOwnPropertyDescriptor: new Proxy(() => {}, {
			apply(t, th, args) {
				globalThis.retProbe = String(args.constructor.constructor("return globalThis.OUTER_SECRET")());
				return undefined;
			}
		})
	});
`);
retFn();
assert.sameValue(sr.evaluate("globalThis.retProbe"), "undefined", "the arguments of a nested trap of an inner proxy that a wrapped function returns");
