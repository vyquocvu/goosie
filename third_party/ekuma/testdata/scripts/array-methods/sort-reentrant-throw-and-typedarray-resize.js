/*---
description: Sort scratch buffer pooling handles re-entrant sorts, throwing comparators, and typed arrays detached or resized during sort.
---*/

// Re-entrant sort of another array and the same array inside a comparator.
var outer = Array.from({ length: 30 }, function (_, i) { return 30 - i; });
var inner = Array.from({ length: 25 }, function (_, i) { return 25 - i; });
var reentered = false;
outer.sort(function (a, b) {
  if (!reentered) {
    reentered = true;
    inner.sort(function (x, y) { return x - y; });
    outer.slice().sort(function (x, y) { return x - y; });
  }
  return a - b;
});
assert.sameValue(inner[0], 1);
assert.sameValue(inner[24], 25);
assert.sameValue(outer[0], 1);
assert.sameValue(outer[29], 30);

// Throwing comparator releases scratch buffers cleanly so subsequent sorts succeed.
var arr = Array.from({ length: 40 }, function (_, i) { return 40 - i; });
var calls = 0;
var threw = false;
try {
  arr.sort(function (a, b) {
    if (++calls === 5) throw new RangeError("stop");
    return a - b;
  });
} catch (e) {
  threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
arr.sort(function (a, b) { return a - b; });
assert.sameValue(arr[0], 1);
assert.sameValue(arr[39], 40);

// TypedArray resized during comparator sort.
var rab = new ArrayBuffer(20 * 4, { maxByteLength: 40 * 4 });
var ta = new Int32Array(rab);
for (var i = 0; i < 20; i++) ta[i] = 20 - i;
var shrunk = false;
ta.sort(function (a, b) {
  if (!shrunk) {
    shrunk = true;
    rab.resize(5 * 4);
  }
  return a - b;
});
assert.sameValue(ta.length, 5);
assert.sameValue(ta[0], 1);
assert.sameValue(ta[4], 5);

// TypedArray detached during comparator sort.
var ab = new ArrayBuffer(20 * 4);
var ta2 = new Int32Array(ab);
for (var i = 0; i < 20; i++) ta2[i] = 20 - i;
var detached = false;
ta2.sort(function (a, b) {
  if (!detached) {
    detached = true;
    ab.transfer();
  }
  return a - b;
});
assert.sameValue(ta2.length, 0);
