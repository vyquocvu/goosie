/*---
description: Spreading a string primitive handles ASCII, astral characters, lone surrogates, String objects, patched iterators, and call argument limits.
---*/

// Empty, ASCII, BMP, astral surrogate pair, and lone surrogates.
assert.sameValue([..."",].length, 0);
assert.sameValue([..."abc"].join(","), "a,b,c");
var mixed = "a\uD800\uDC00\uD800x\uDC00\uD83D\uDE00";
var parts = [...mixed];
assert.sameValue(parts.length, 6);
assert.sameValue(parts[0], "a");
assert.sameValue(parts[1], "\uD800\uDC00");
assert.sameValue(parts[2], "\uD800");
assert.sameValue(parts[3], "x");
assert.sameValue(parts[4], "\uDC00");
assert.sameValue(parts[5], "\uD83D\uDE00");

// String object with own [Symbol.iterator] must not bypass to primitive fast path.
var so = new String("ab");
so[Symbol.iterator] = function () {
  var i = 0;
  var vals = ["X", "Y"];
  return { next: function () { return i < vals.length ? { value: vals[i++], done: false } : { value: undefined, done: true }; } };
};
assert.sameValue([...so].join(","), "X,Y");

// Patched String.prototype[Symbol.iterator] must be called.
var origIter = String.prototype[Symbol.iterator];
try {
  String.prototype[Symbol.iterator] = function () {
    var done = false;
    return { next: function () { if (done) return { value: undefined, done: true }; done = true; return { value: "patched", done: false }; } };
  };
  assert.sameValue([..."abc"].join(","), "patched");
} finally {
  String.prototype[Symbol.iterator] = origIter;
}

// Patched %StringIteratorPrototype%.next must be called.
var strIterProto = Object.getPrototypeOf(""[Symbol.iterator]());
var origNext = strIterProto.next;
try {
  var calls = 0;
  strIterProto.next = function () {
    calls++;
    return origNext.call(this);
  };
  assert.sameValue([..."hi"].join(","), "h,i");
  assert.sameValue(calls, 3);
} finally {
  strIterProto.next = origNext;
}

// Call spread exceeding MaxCallArgs throws RangeError.
function id() { return arguments.length; }
var huge = "a".repeat((1 << 24) + 1);
var threw = false;
try {
  id(...huge);
} catch (e) {
  threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
