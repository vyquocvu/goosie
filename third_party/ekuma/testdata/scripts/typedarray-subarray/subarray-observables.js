/*---
description: TypedArray.prototype.subarray fast path preserves constructor/species getters, detachment, and RAB resize checks.
---*/

// constructor and @@species getters must both run even when resolving to intrinsic Uint8Array.
var log = [];
var u = new Uint8Array([1, 2, 3, 4]);
var fakeCtor = {};
Object.defineProperty(fakeCtor, Symbol.species, {
  get: function () {
    log.push("species");
    return Uint8Array;
  },
});
Object.defineProperty(u, "constructor", {
  get: function () {
    log.push("ctor");
    return fakeCtor;
  },
});
var sub = u.subarray(1, 3);
assert.sameValue(log.join(","), "ctor,species");
assert.sameValue(sub.length, 2);
assert.sameValue(sub[0], 2);
assert.sameValue(sub[1], 3);

// Detaching the buffer during @@species getter must throw TypeError.
var ab = new ArrayBuffer(8);
var u2 = new Uint8Array(ab);
Object.defineProperty(u2, "constructor", {
  get: function () {
    ab.transfer();
    return Uint8Array;
  },
});
var threw = false;
try {
  u2.subarray(0, 4);
} catch (e) {
  threw = e instanceof TypeError;
}
assert.sameValue(threw, true);

// Shrinking a resizable ArrayBuffer during constructor getter must throw RangeError on out-of-bounds.
var rab = new ArrayBuffer(16, { maxByteLength: 32 });
var u3 = new Uint8Array(rab);
Object.defineProperty(u3, "constructor", {
  get: function () {
    rab.resize(4);
    return Uint8Array;
  },
});
threw = false;
try {
  u3.subarray(8);
} catch (e) {
  threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
