/*---
description: Indexed reads and stores on wrapped concatenated strings with two-sided concat counts.
---*/

var x = "abcdefgh";
var s1 = "<" + x + ">";
var s2 = "<" + s1 + ">";
var s3 = "<" + s2 + ">";
var t1 = `<${x}>`;
var t2 = `<${t1}>`;
var t3 = `<${t2}>`;

function check(s, expected) {
  assert.sameValue(s, expected);
  assert.sameValue(s[0], expected[0]);
  assert.sameValue(s[1], expected[1]);

  var collected = "";
  for (var i = 0; i < s.length; i++) {
    collected += s[i];
  }
  assert.sameValue(collected, expected);

  // Fused add into index read (s[i + 1]).
  var shifted = "";
  for (var j = 0; j < s.length - 1; j++) {
    shifted += s[j + 1];
  }
  assert.sameValue(shifted, expected.slice(1));

  // Strict-mode indexed store on a primitive string must throw TypeError.
  var threw = false;
  try {
    (function (str) {
      "use strict";
      str[0] = "z";
    })(s);
  } catch (e) {
    threw = e instanceof TypeError;
  }
  assert.sameValue(threw, true);
}

check(s1, "<abcdefgh>");
check(s2, "<<abcdefgh>>");
check(s3, "<<<abcdefgh>>>");
check(t1, "<abcdefgh>");
check(t2, "<<abcdefgh>>");
check(t3, "<<<abcdefgh>>>");
