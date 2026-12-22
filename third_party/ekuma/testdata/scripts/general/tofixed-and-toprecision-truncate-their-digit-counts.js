// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "toFixed and toPrecision truncate a fractional count of digits, take NaN as zero, and check the range of the count after Infinity"
---*/

function fixed(n, digits) { return n.toFixed(digits); }
function precise(n, digits) { return n.toPrecision(digits); }
let rejected = false;
try { precise(1, 0.5); } catch (e) { rejected = e instanceof RangeError; }
assert.sameValue(fixed(2.5, -0.5), "3", "toFixed of -0.5 digits");
assert.sameValue(fixed(2.5, NaN), "3", "toFixed of NaN digits");
assert.sameValue(fixed(0, 100.9).length, 102, "toFixed of 100.9 digits");
assert.sameValue(precise(2.5, 1.9), "3", "toPrecision of 1.9 digits");
assert.sameValue(precise(Infinity, 0.5), "Infinity", "toPrecision of Infinity");
assert.sameValue(precise(0, 100.9).length, 101, "toPrecision of 100.9 digits");
assert.sameValue(rejected, true, "toPrecision of 0.5 digits");
