/*---
description: Two-sided string concatenation preserves immutability on branching and surrogate pairs.
---*/

// Build a string from both sides to trigger the double-ended buffer.
var s = "";
for (var i = 0; i < 200; i++) {
  s = "a" + s + "b";
}
assert.sameValue(s.length, 400);
assert.sameValue(s.slice(0, 5), "aaaaa");
assert.sameValue(s.slice(-5), "bbbbb");

// Branching from the same string must keep every version immutable.
var p1 = "1" + s;
var p2 = "2" + s;
var s1 = s + "3";
var s2 = s + "4";
assert.sameValue(p1[0], "1");
assert.sameValue(p2[0], "2");
assert.sameValue(s1[s1.length - 1], "3");
assert.sameValue(s2[s2.length - 1], "4");
assert.sameValue(s.length, 400);
assert.sameValue(s[0], "a");
assert.sameValue(s[s.length - 1], "b");

// Alternating separate statements.
var t = "";
for (var j = 0; j < 100; j++) {
  t = "x" + t;
  t = t + "y";
}
assert.sameValue(t.length, 200);
assert.sameValue(t.slice(0, 3), "xxx");
assert.sameValue(t.slice(-3), "yyy");

// Surrogate pair joined at boundary of a deque-backed string.
var u = "";
for (var k = 0; k < 50; k++) {
  u = "p" + u + "q";
}
var withHigh = u + "\uD83D";
var paired = withHigh + "\uDE00";
assert.sameValue(paired.codePointAt(paired.length - 2), 0x1F600);
assert.sameValue(withHigh.charCodeAt(withHigh.length - 1), 0xD83D);

// concat and padEnd/padStart.
var c = "";
for (var m = 0; m < 100; m++) {
  c = c.concat("ab");
}
assert.sameValue(c.length, 200);
assert.sameValue(c.slice(0, 4), "abab");

var pe = "";
for (var m = 0; m < 100; m++) {
  pe = pe.padEnd(pe.length + 2, "cd");
}
assert.sameValue(pe.length, 200);
assert.sameValue(pe.slice(-4), "cdcd");

var ps = "";
for (var m = 0; m < 100; m++) {
  ps = ps.padStart(ps.length + 2, "ef");
}
assert.sameValue(ps.length, 200);
assert.sameValue(ps.slice(0, 4), "efef");
