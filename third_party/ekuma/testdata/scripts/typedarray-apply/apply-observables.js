/*---
description: TypedArray apply fast path preserves length getters, detached buffers, and fromCharCode conversion order.
---*/

// Overridden length property on a TypedArray must be observed.
var u = new Uint8Array([65, 66, 67, 68]);
var lengthReads = 0;
Object.defineProperty(u, "length", {
  get: function () {
    lengthReads++;
    return 2;
  },
});
assert.sameValue(String.fromCharCode.apply(null, u), "AB");
assert.sameValue(lengthReads, 1);

// Detached buffer passes 0 arguments.
var ab = new ArrayBuffer(4);
var v = new Uint8Array(ab);
v[0] = 65;
ab.transfer();
assert.sameValue(String.fromCharCode.apply(null, v), "");

// Resizable ArrayBuffer shrunk out of bounds passes 0 arguments.
var rab = new ArrayBuffer(8, { maxByteLength: 16 });
var rv = new Uint8Array(rab, 4, 4);
rv[0] = 65;
rab.resize(2);
assert.sameValue(String.fromCharCode.apply(null, rv), "");

// String.fromCharCode transitioning from ASCII to non-ASCII converts each arg once in order.
var log = [];
function A(name, val) {
  return {
    valueOf: function () {
      log.push(name);
      return val;
    },
  };
}
var s = String.fromCharCode(A("a", 65), A("b", 66), A("c", 0x3042), A("d", 67));
assert.sameValue(s, "ABあC");
assert.sameValue(log.join(","), "a,b,c,d");
