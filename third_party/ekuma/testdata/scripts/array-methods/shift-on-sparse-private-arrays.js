/*---
description: Sparse private-shape array shift fast path preserves element order, descriptors, named properties, and prototype index hooks.
---*/

function makeSparsePrivate() {
  var a = [];
  for (var i = 0; i < 3000; i++) a[i] = i;
  for (var i = 2999; i > 0; i--) {
    if (i % 1024 !== 0) delete a[i];
  }
  for (var i = 0; i < 80; i++) a.push(10000 + i);
  return a;
}

// Present index 0, then absent index 0, then repeated push/shift.
var a = makeSparsePrivate();
assert.sameValue(a.shift(), 0);
assert.sameValue(a.length, 3079);
assert.sameValue(0 in a, false);
assert.sameValue(a[1023], 1024);
assert.sameValue(a[2999], 10000);
assert.sameValue(a[3078], 10079);

assert.sameValue(a.shift(), undefined);
assert.sameValue(a.length, 3078);
assert.sameValue(a[1022], 1024);
assert.sameValue(a[2998], 10000);

// Non-configurable index 0 must throw TypeError when index 1 is a hole.
var b = makeSparsePrivate();
Object.defineProperty(b, 0, { value: 99, writable: true, enumerable: true, configurable: false });
var threw = false;
try {
  b.shift();
} catch (e) {
  threw = e instanceof TypeError;
}
assert.sameValue(threw, true);
assert.sameValue(b[0], 99);

// Accessor at a sparse index must still run on shift.
var c = makeSparsePrivate();
var getterCalls = 0;
Object.defineProperty(c, 1024, {
  get: function () { getterCalls++; return 777; },
  configurable: true,
  enumerable: true,
});
assert.sameValue(c.shift(), 0);
assert.sameValue(getterCalls, 1);
assert.sameValue(c[1023], 777);

// Named properties must survive shift intact.
var d = makeSparsePrivate();
d.tag = "keep";
assert.sameValue(d.shift(), 0);
assert.sameValue(d.tag, "keep");
assert.sameValue(d[1023], 1024);

// Prototype index getter must be observed when shifting over holes.
var e = makeSparsePrivate();
var protoHits = 0;
Object.defineProperty(Array.prototype, 1, {
  get: function () { protoHits++; return 555; },
  configurable: true,
});
try {
  assert.sameValue(e.shift(), 0);
  assert.sameValue(protoHits, 1);
  assert.sameValue(e[0], 555);
} finally {
  delete Array.prototype[1];
}
