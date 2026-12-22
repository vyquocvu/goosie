// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "JSON.parse of escaped non-ASCII strings preserves UTF-16 length, indexing, and iteration"
flags: [noStrict]
---*/

function checkString(got, wantUnits, label) {
  var want = String.fromCharCode.apply(null, wantUnits);
  assert.sameValue(got.length, want.length, label + " length");
  assert.sameValue(got, want, label + " ===");
  for (var i = 0; i < want.length; i++) {
    assert.sameValue(got.charCodeAt(i), want.charCodeAt(i), label + " charCodeAt(" + i + ")");
    assert.sameValue(got[i], want[i], label + " index " + i);
    assert.sameValue(got.codePointAt(i), want.codePointAt(i), label + " codePointAt(" + i + ")");
  }
  var gotIter = [...got];
  var wantIter = [...want];
  assert.sameValue(gotIter.length, wantIter.length, label + " iter length");
  for (var j = 0; j < wantIter.length; j++) {
    assert.sameValue(gotIter[j], wantIter[j], label + " iter " + j);
  }
}

var cases = [
  { name: "latin1", esc: "\\u00e9", units: [0x00e9] },
  { name: "bmp", esc: "\\u3042", units: [0x3042] },
  { name: "astral", esc: "\\ud83d\\ude00", units: [0xd83d, 0xde00] },
  { name: "lone-high", esc: "\\ud83d", units: [0xd83d] },
  { name: "lone-low", esc: "\\ude00", units: [0xde00] },
];

// Byte lengths on both sides of 7, 64, and 256 bytes.
var pads = [2, 10, 60, 70, 250, 270];

for (var ci = 0; ci < cases.length; ci++) {
  var c = cases[ci];
  for (var pi = 0; pi < pads.length; pi++) {
    var pad = pads[pi];
    var suffix = "x".repeat(pad);
    var wantUnits = c.units.slice();
    for (var k = 0; k < pad; k++) {
      wantUnits.push(0x78);
    }
    var jsonStr = '"' + c.esc + suffix + '"';
    var tag = c.name + "+" + pad;

    checkString(JSON.parse(jsonStr), wantUnits, tag + " top");
    checkString(JSON.parse("[" + jsonStr + "]")[0], wantUnits, tag + " array");
    checkString(JSON.parse('{"k":' + jsonStr + "}").k, wantUnits, tag + " object");

    var revived = JSON.parse('{"k":' + jsonStr + "}", function(k, v) {
      return v;
    });
    checkString(revived.k, wantUnits, tag + " reviver");
  }
}
