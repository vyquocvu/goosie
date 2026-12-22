// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.join throws RangeError at the overflow point without reading past it"
---*/

// Dense array with 1 MiB separator: throws RangeError at the overflow index
// (1024 on 64-bit, 128 on 32-bit) and does not read elements past that point.
{
	const sep = "x".repeat(1 << 20);
	let reads = 0;
	let sentinelCalled = false;
	const a = new Array(1100);
	for (let i = 0; i < 1099; i++) {
		a[i] = {
			toString() {
				reads++;
				return "";
			},
		};
	}
	a[1099] = {
		toString() {
			sentinelCalled = true;
			throw new EvalError("should not be reached");
		},
	};
	let caught = null;
	try {
		a.join(sep);
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught instanceof RangeError, true, "dense join throws RangeError");
	assert.sameValue(sentinelCalled, false, "sentinel element after overflow is not read");
	assert.sameValue(reads === 1024 || reads === 128, true, "reads stopped at exact overflow boundary: " + reads);
}

// Sparse array with a throwing element past the separator overflow point.
{
	const log = [];
	const a = [];
	a.length = 4294967295;
	a[4000000000] = {
		toString() {
			log.push("ts");
			throw new EvalError("mine");
		},
	};
	let caught = null;
	try {
		a.join("ab");
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught instanceof RangeError, true, "sparse join throws RangeError");
	assert.sameValue(log.length, 0, "toString past overflow is not called");
}

// Reconfigured dense array with own getter at index 1 that shrinks later elements.
{
	const big = "x".repeat(1 << 20);
	const a = new Array(1025).fill(big);
	let getterCalled = false;
	Object.defineProperty(a, 1, {
		get() {
			getterCalled = true;
			a.fill("", 2);
			return "ok";
		},
	});
	const res = a.join("");
	assert.sameValue(getterCalled, true, "own sparse getter at index 1 is invoked");
	assert.sameValue(res.length, (1 << 20) + 2, "join succeeds after getter shrinks later elements");
	assert.sameValue(res.endsWith("ok"), true, "join includes getter return value");
}

// Reconfigured dense array with non-writable Symbol at index 1 throws TypeError, not RangeError.
{
	const big = "x".repeat(1 << 20);
	const a = new Array(1025).fill(big);
	Object.defineProperty(a, 1, {
		value: Symbol("s"),
		writable: false,
	});
	let caught = null;
	try {
		a.join("");
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught instanceof TypeError, true, "non-writable Symbol at index 1 throws TypeError");
}
