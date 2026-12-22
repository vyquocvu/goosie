/*---
description: Hole-filling fast path on plain arrays respects non-extensible arrays and prototype index accessors.
---*/

function expectThrows(ctor, fn) {
  var caught = null;
  try {
    fn();
  } catch (e) {
    caught = e;
  }
  assert.sameValue(caught instanceof ctor, true);
}

// Preallocate and fill sequentially.
var a = new Array(100);
for (var i = 0; i < 100; i++) {
  a[i] = i * 2;
}
assert.sameValue(a.length, 100);
assert.sameValue(a[0], 0);
assert.sameValue(a[99], 198);

// Fill holes out of order.
var b = new Array(10);
b[5] = "mid";
b[0] = "first";
b[2] = 42;
assert.sameValue(b[0], "first");
assert.sameValue(b[2], 42);
assert.sameValue(b[5], "mid");
assert.sameValue(1 in b, false);

// Non-extensible array must refuse filling holes.
var ne = new Array(5);
Object.preventExtensions(ne);
expectThrows(TypeError, function () {
  "use strict";
  ne[0] = 1;
});
assert.sameValue(0 in ne, false);

// Prototype index setter must be invoked when storing into a hole.
var log = [];
Object.defineProperty(Array.prototype, 1, {
  set: function (v) { log.push(v); },
  configurable: true,
});
try {
  var c = new Array(4);
  c[0] = 10;
  c[1] = 20;
  c[2] = 30;
  assert.sameValue(log.join(","), "20");
  assert.sameValue(Object.prototype.hasOwnProperty.call(c, 1), false);
  assert.sameValue(c[0], 10);
  assert.sameValue(c[2], 30);
} finally {
  delete Array.prototype[1];
}
