// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "legacy RegExp static getters work on a fresh non-ASCII subject over 32 bytes"
---*/

// Capture at index 0 on an unmeasured non-ASCII string over 32 bytes.
var s1 = "é".repeat(16) + "x";
/(é)/.exec(s1);
assert.sameValue(RegExp.$1, "é");

// leftContext for a match starting between 1 and 64 code units.
var s2 = "é".repeat(20) + "b";
assert.sameValue(/b/.test(s2), true);
assert.sameValue(RegExp.leftContext, "é".repeat(20));

function fresh(n, tail) {
  return "é".repeat(n) + tail;
}

// Each legacy static getter once on a fresh unmeasured string.
var matchAtZero = [
  ["input", "é".repeat(16) + "x"],
  ["$_", "é".repeat(16) + "x"],
  ["lastMatch", "é"],
  ["$&", "é"],
  ["lastParen", "é"],
  ["$+", "é"],
  ["rightContext", "é".repeat(15) + "x"],
  ["$'", "é".repeat(15) + "x"],
];
for (var i = 0; i < matchAtZero.length; i++) {
  /(é)/.exec(fresh(16, "x"));
  assert.sameValue(RegExp[matchAtZero[i][0]], matchAtZero[i][1]);
}

var leftGetters = ["leftContext", "$`"];
for (var i = 0; i < leftGetters.length; i++) {
  /b/.test(fresh(20, "b"));
  assert.sameValue(RegExp[leftGetters[i]], "é".repeat(20));
}

// $1 through $9 each starting at index 0 on a fresh unmeasured string.
for (var g = 1; g <= 9; g++) {
  var re = new RegExp("()".repeat(g - 1) + "(é)");
  re.exec(fresh(16, "x"));
  assert.sameValue(RegExp["$" + g], "é");
}
