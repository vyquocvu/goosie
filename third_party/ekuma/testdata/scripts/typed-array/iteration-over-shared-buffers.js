// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "iteration over typed arrays on shared buffers"
---*/

var bigints = new BigUint64Array(new SharedArrayBuffer(16));
bigints.set([2n ** 64n - 1n, 1n]);
assert.sameValue([...bigints].join(), "18446744073709551615,1");

var bytes = new Uint8Array(new SharedArrayBuffer(8));
bytes.set([1, 2, 3, 4, 5, 6, 7, 8]);
var entries = [...new Int8Array(bytes.buffer, 2, 3).entries()];
assert.sameValue(entries.length, 3);
assert.sameValue(entries[0].length, 2);
assert.sameValue(entries[0][0], 0);
assert.sameValue(entries[0][1], 3);
assert.sameValue(entries[1].length, 2);
assert.sameValue(entries[1][0], 1);
assert.sameValue(entries[1][1], 4);
assert.sameValue(entries[2].length, 2);
assert.sameValue(entries[2][0], 2);
assert.sameValue(entries[2][1], 5);

var growable = new SharedArrayBuffer(2, { maxByteLength: 4 });
var tracking = new Uint8Array(growable);
var visited = [];
var it = tracking.values();
for (var x of it) {
  visited.push(x);
  if (visited.length === 2) {
    growable.grow(3);
    tracking[2] = 9;
  }
}
growable.grow(4);
assert.sameValue(visited.join(), "0,0,9");
assert.sameValue(it.next().done, true);
