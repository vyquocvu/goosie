/*---
description: Constant-index typed array fast paths handle NaN, out-of-range values, clamping, detached/resized buffers, non-number valueOf order, prototype chains, and packed-int array appends.
---*/

// NaN, Infinity, negative, and out-of-range values per numeric typed array type.
var i8 = new Int8Array(4);
i8[0] = 128; i8[1] = -129; i8[2] = NaN; i8[3] = Infinity;
assert.sameValue(i8[0], -128);
assert.sameValue(i8[1], 127);
assert.sameValue(i8[2], 0);
assert.sameValue(i8[3], 0);

var u8 = new Uint8Array(4);
u8[0] = -1; u8[1] = 256; u8[2] = NaN; u8[3] = 1e20;
assert.sameValue(u8[0], 255);
assert.sameValue(u8[1], 0);
assert.sameValue(u8[2], 0);
assert.sameValue(u8[3], 0);

var u8c = new Uint8ClampedArray(6);
u8c[0] = -5; u8c[1] = 300; u8c[2] = NaN; u8c[3] = 0.5; u8c[4] = 1.5; u8c[5] = 2.5;
assert.sameValue(u8c[0], 0);
assert.sameValue(u8c[1], 255);
assert.sameValue(u8c[2], 0);
assert.sameValue(u8c[3], 0);
assert.sameValue(u8c[4], 2);
assert.sameValue(u8c[5], 2);

var i16 = new Int16Array(3);
i16[0] = 32768; i16[1] = -32769; i16[2] = NaN;
assert.sameValue(i16[0], -32768);
assert.sameValue(i16[1], 32767);
assert.sameValue(i16[2], 0);

var u16 = new Uint16Array(3);
u16[0] = -1; u16[1] = 65536; u16[2] = NaN;
assert.sameValue(u16[0], 65535);
assert.sameValue(u16[1], 0);
assert.sameValue(u16[2], 0);

var f32 = new Float32Array(3);
f32[0] = 1.5; f32[1] = NaN; f32[2] = Infinity;
assert.sameValue(f32[0], 1.5);
assert.sameValue(Number.isNaN(f32[1]), true);
assert.sameValue(f32[2], Infinity);

// Detached view: constant-index read returns undefined, store is a no-op.
var dab = new ArrayBuffer(16);
var df32 = new Float32Array(dab);
df32[0] = 3.5;
dab.transfer();
assert.sameValue(df32[0], undefined);
df32[0] = 9.5;
assert.sameValue(df32[0], undefined);

// Out-of-bounds constant index returns undefined and ignores store.
assert.sameValue(u8[10], undefined);
u8[10] = 42;
assert.sameValue(u8[10], undefined);

// Length-tracking view of a resizable buffer shrunk between stores.
var rab = new ArrayBuffer(16, { maxByteLength: 32 });
var track = new Float32Array(rab);
track[0] = 1;
track[2] = 3;
assert.sameValue(track[2], 3);
rab.resize(8);
assert.sameValue(track[2], undefined);
track[2] = 99;
rab.resize(16);
assert.sameValue(track[2], 0);

// Non-number value invokes valueOf in spec order (even if it detaches the buffer).
var vab = new ArrayBuffer(8);
var vu8 = new Uint8Array(vab);
var order = [];
vu8[0] = { valueOf: function () { order.push("v0"); return 7; } };
vu8[1] = { valueOf: function () { order.push("v1"); vab.transfer(); return 9; } };
assert.sameValue(order.join(","), "v0,v1");
assert.sameValue(vu8[0], undefined);

// Typed array on a prototype chain.
var protoTA = new Uint8Array([10, 20, 30]);
var child = Object.create(protoTA);
assert.sameValue(child[1], 20);
child[1] = 99;
assert.sameValue(protoTA[1], 20);
assert.sameValue(child[1], 99);

// Constant-index append onto a packed-int array (>= 128 elements), plus -0 and float fallback.
var packed = [];
for (var k = 0; k < 130; k++) packed.push(k);
packed[130] = 130;
packed[131] = 131;
assert.sameValue(packed.length, 132);
assert.sameValue(packed[130], 130);
assert.sameValue(packed[131], 131);
packed[132] = -0;
assert.sameValue(Object.is(packed[132], -0), true);
packed[133] = 1.5;
assert.sameValue(packed[133], 1.5);
