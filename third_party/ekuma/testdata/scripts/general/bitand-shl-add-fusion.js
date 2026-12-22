// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Fused (x & mask) << shift + acc preserves surrounding locals and string appends across fast and slow paths"
---*/

function runLoop(inputs, startAcc) {
  let acc = startAcc;
  let log = "head:";
  let extra = "keep";
  for (let i = 0; i < inputs.length; i++) {
    const x = inputs[i];
    acc = ((x & 0xff) << 8) + acc;
    if (i % 2 === 0) {
      log += "[" + i + ":" + extra + "]";
    }
  }
  return { acc, log, extra };
}

const r1 = runLoop([1, 2, 3, 255, 0x1234], 0);
assert.sameValue(r1.acc, ((1 + 2 + 3 + 255 + 0x34) << 8), "fast numeric loop sum");
assert.sameValue(r1.log, "head:[0:keep][2:keep][4:keep]", "string append preserved");
assert.sameValue(r1.extra, "keep", "local variable preserved");

// Transition acc from number to string mid-loop (fast -> slow path).
function runTransition(inputs) {
  let acc = 0;
  let s = "prefix-";
  for (let i = 0; i < inputs.length; i++) {
    const x = inputs[i];
    if (i === 2) {
      acc = "s:" + acc + ":";
    }
    acc = ((x & 0x0f) << 4) + acc;
    s += String(i);
  }
  return { acc, s };
}

const r2 = runTransition([1, 2, 3, { valueOf() { return 4; } }]);
assert.sameValue(r2.acc, "6448s:48:", "fast-to-slow acc transition");
assert.sameValue(r2.s, "prefix-0123", "string append across transition");
