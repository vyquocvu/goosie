// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A DataView of an empty immutable buffer reads out of range, and a DataView of fixed length on a shrunk buffer is out of bounds"
---*/

function errorName(f) {
	try {
		f();
		return "no error";
	} catch (e) {
		return e.constructor.name;
	}
}

const immutableView = new DataView(new ArrayBuffer(0).sliceToImmutable());
assert.sameValue(errorName(() => immutableView.getUint8(0)), "RangeError", "an empty immutable buffer");

const buffer = new ArrayBuffer(1, { maxByteLength: 1 });
const fixedView = new DataView(buffer, 0, 1);
buffer.resize(0);
assert.sameValue(errorName(() => fixedView.getUint8(0)), "TypeError", "a shrunk buffer");
