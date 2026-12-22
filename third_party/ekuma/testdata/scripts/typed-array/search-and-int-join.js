// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "TypedArray indexOf/lastIndexOf/includes on 2/4/8-byte types and integer join across short and 256-byte chunk boundaries"
---*/

// 2-byte, 4-byte, and 8-byte TypedArray search (NaN, -0, unrepresentable needles)
for (const Ctor of [Int16Array, Uint16Array, Float16Array, Int32Array, Uint32Array, Float32Array, Float64Array]) {
	const a = new Ctor([0, 1, -0, 42, 1]);
	assert.sameValue(a.indexOf(-0), 0, Ctor.name + " indexOf(-0)");
	assert.sameValue(a.lastIndexOf(-0), 2, Ctor.name + " lastIndexOf(-0)");
	assert.sameValue(a.includes(-0), true, Ctor.name + " includes(-0)");
	assert.sameValue(a.indexOf(42), 3, Ctor.name + " indexOf(42)");
	assert.sameValue(a.lastIndexOf(1), 4, Ctor.name + " lastIndexOf(1)");
	assert.sameValue(a.indexOf(1.5), -1, Ctor.name + " indexOf(1.5)");
	assert.sameValue(a.includes(1.5), false, Ctor.name + " includes(1.5)");
	assert.sameValue(a.indexOf("42"), -1, Ctor.name + " indexOf('42')");
	assert.sameValue(a.indexOf(NaN), -1, Ctor.name + " indexOf(NaN)");
	assert.sameValue(a.includes(NaN), false, Ctor.name + " includes(NaN) without NaN");
}

for (const Ctor of [Float16Array, Float32Array, Float64Array]) {
	const a = new Ctor([1, NaN, 2, NaN]);
	assert.sameValue(a.indexOf(NaN), -1, Ctor.name + " indexOf(NaN)");
	assert.sameValue(a.lastIndexOf(NaN), -1, Ctor.name + " lastIndexOf(NaN)");
	assert.sameValue(a.includes(NaN), true, Ctor.name + " includes(NaN)");
	assert.sameValue(a.includes(NaN, 2), true, Ctor.name + " includes(NaN, 2)");
}

// Buffer that shrinks in fromIndex's valueOf
for (const Ctor of [Uint16Array, Int32Array, Float64Array]) {
	const rab = new ArrayBuffer(8 * Ctor.BYTES_PER_ELEMENT, { maxByteLength: 8 * Ctor.BYTES_PER_ELEMENT });
	const ta = new Ctor(rab);
	for (let i = 0; i < 8; i++) {
		ta[i] = i + 1;
	}
	const shrink = {
		valueOf() {
			rab.resize(2 * Ctor.BYTES_PER_ELEMENT);
			return 0;
		},
	};
	assert.sameValue(ta.indexOf(5, shrink), -1, Ctor.name + " indexOf after shrink");
	rab.resize(8 * Ctor.BYTES_PER_ELEMENT);
	for (let i = 0; i < 8; i++) {
		ta[i] = i + 1;
	}
	assert.sameValue(ta.includes(5, shrink), false, Ctor.name + " includes after shrink");
	rab.resize(8 * Ctor.BYTES_PER_ELEMENT);
	for (let i = 0; i < 8; i++) {
		ta[i] = i + 1;
	}
	assert.sameValue(ta.lastIndexOf(5, {
		valueOf() {
			rab.resize(2 * Ctor.BYTES_PER_ELEMENT);
			return 7;
		},
	}), -1, Ctor.name + " lastIndexOf after shrink");
}

// Integer joins: short (<= 8 bytes), <= 256 bytes, and across the 256-byte chunk boundary
assert.sameValue(new Uint8Array([1, 22, 133]).join(), "1,22,133");
assert.sameValue(new Uint8Array([1, 22, 133]).join(""), "122133");
assert.sameValue(new Int8Array([-128, 0, 127]).join(","), "-128,0,127");
assert.sameValue(new Uint16Array([0, 65535]).join("-"), "0-65535");
assert.sameValue(new Int16Array([-32768, 32767]).join(":"), "-32768:32767");
assert.sameValue(new Uint32Array([0, 4294967295]).join(","), "0,4294967295");
assert.sameValue(new Int32Array([-2147483648, 2147483647]).join(","), "-2147483648,2147483647");

for (const len of [60, 63, 64, 65, 80, 100]) {
	const u8 = new Uint8Array(len);
	const expected = [];
	for (let i = 0; i < len; i++) {
		u8[i] = (i * 37) & 255;
		expected.push(String(u8[i]));
	}
	assert.sameValue(u8.join(","), expected.join(","), "Uint8Array len=" + len + " comma");
	assert.sameValue(u8.join(""), expected.join(""), "Uint8Array len=" + len + " empty");
	assert.sameValue(u8.join(" | "), expected.join(" | "), "Uint8Array len=" + len + " multi-char");
}
