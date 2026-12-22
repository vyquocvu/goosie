// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Cross-realm Array.prototype.join and toLocaleString share per-agent cycle detection guards"
---*/

{
	const r1 = $262.createRealm();
	const r2 = $262.createRealm();
	const a = [null, "x"];
	a[0] = a;
	Object.setPrototypeOf(a, r2.global.Array.prototype);

	assert.sameValue(r1.global.Array.prototype.join.call(a), ",x");
	assert.sameValue(r1.global.Array.prototype.toString.call(a), ",x");
	assert.sameValue(r1.global.Array.prototype.toLocaleString.call(a), ",x");

	const b = [null, 1234.5];
	b[0] = b;
	Object.setPrototypeOf(b, r2.global.Array.prototype);
	assert.sameValue(r1.global.Array.prototype.toLocaleString.call(b, "de"), ",1.234,5");
}

{
	// TypedArray.prototype.toLocaleString whose element hook re-enters a cyclic array in another realm.
	const r1 = $262.createRealm();
	const r2 = $262.createRealm();
	const ta = new r1.global.Uint8Array([1, 2]);
	const cyc = [ta, "end"];
	Object.setPrototypeOf(cyc, r2.global.Array.prototype);
	let calls = 0;
	r1.global.Number.prototype.toLocaleString = function () {
		calls++;
		if (this.valueOf() === 1) {
			return r2.global.Array.prototype.toLocaleString.call(cyc);
		}
		return "two";
	};
	assert.sameValue(r1.global.Array.prototype.toLocaleString.call(cyc), ",two,end");
	assert.sameValue(calls, 2);
}

{
	// TypedArray.prototype.toLocaleString re-entering the same TypedArray across realms.
	const r1 = $262.createRealm();
	const r2 = $262.createRealm();
	const ta = new r1.global.Uint8Array([1, 2]);
	let calls = 0;
	r1.global.Number.prototype.toLocaleString = function () {
		calls++;
		if (this.valueOf() === 1) {
			return r2.global.Uint8Array.prototype.toLocaleString.call(ta);
		}
		return "two";
	};
	assert.sameValue(r1.global.Uint8Array.prototype.toLocaleString.call(ta), ",two");
	assert.sameValue(calls, 2);
}

{
	// Exceptions thrown mid-traversal across realms unwind all active join guards.
	const r1 = $262.createRealm();
	const r2 = $262.createRealm();
	let shouldThrow = true;
	const bomb = {
		toString() {
			if (shouldThrow) {
				throw new Error("boom-join");
			}
			return "ok";
		},
		toLocaleString() {
			if (shouldThrow) {
				throw new Error("boom-locale");
			}
			return "ok-locale";
		},
	};
	const outer = [null, "z"];
	const inner = [outer, bomb];
	outer[0] = inner;
	Object.setPrototypeOf(outer, r1.global.Array.prototype);
	Object.setPrototypeOf(inner, r2.global.Array.prototype);

	let joinErr = null;
	try {
		r1.global.Array.prototype.join.call(outer);
	} catch (e) {
		joinErr = e;
	}
	assert.sameValue(joinErr instanceof Error, true);
	assert.sameValue(joinErr.message, "boom-join");
	shouldThrow = false;
	assert.sameValue(r1.global.Array.prototype.join.call(outer), ",ok,z");
	assert.sameValue(r2.global.Array.prototype.join.call(inner), ",z,ok");

	shouldThrow = true;
	let localeErr = null;
	try {
		r1.global.Array.prototype.toLocaleString.call(outer);
	} catch (e) {
		localeErr = e;
	}
	assert.sameValue(localeErr instanceof Error, true);
	assert.sameValue(localeErr.message, "boom-locale");
	shouldThrow = false;
	assert.sameValue(r1.global.Array.prototype.toLocaleString.call(outer), ",ok-locale,z");
	assert.sameValue(r2.global.Array.prototype.toLocaleString.call(inner), ",z,ok-locale");
}
