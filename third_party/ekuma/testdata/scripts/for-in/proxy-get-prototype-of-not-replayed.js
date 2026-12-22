// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "for-in does not replay Proxy getPrototypeOf when lookahead resolves a lazy prototype"
---*/

{
	let calls = 0;
	const p = new Proxy({}, {
		getPrototypeOf() {
			calls++;
			return calls === 1 ? Object.create(function() {}) : { leaked: 1 };
		},
	});
	const keys = [];
	for (const k in p) keys.push(k);
	assert.sameValue(calls, 1, "first prototype retained on lookahead retry");
	assert.sameValue(keys.join(","), "", "no keys leaked from second trap result");
}

{
	let calls = 0;
	const p = new Proxy({}, {
		getPrototypeOf() {
			calls++;
			if (calls > 5) return null;
			return Object.create(function() {});
		},
	});
	const keys = [];
	for (const k in p) keys.push(k);
	assert.sameValue(calls, 1, "repeated fresh lazy prototypes do not replay trap");
	assert.sameValue(keys.join(","), "", "no keys enumerated");
}

{
	let calls = 0;
	const base = { visible: 1, hidden: 2 };
	const fn = function() {};
	Object.setPrototypeOf(fn, base);
	const mid = Object.create(fn);
	Object.defineProperty(mid, "hidden", { value: 3, enumerable: false });
	const p = new Proxy({}, {
		getPrototypeOf() {
			calls++;
			return calls === 1 ? mid : { leaked: 1 };
		},
	});
	const keys = [];
	for (const k in p) keys.push(k);
	assert.sameValue(calls, 1, "shadowing chain calls getPrototypeOf once");
	assert.sameValue(keys.join(","), "visible", "non-enumerable mid key still shadows base key");
}

{
	let calls = 0;
	const err = new TypeError("stop");
	const p = new Proxy({}, {
		getPrototypeOf() {
			calls++;
			throw err;
		},
	});
	let caught;
	try {
		for (const k in p) {
			void k;
		}
	} catch (e) {
		caught = e;
	}
	assert.sameValue(calls, 1, "throwing getPrototypeOf runs once");
	assert.sameValue(caught, err, "proxy exception propagates");
}
