// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "deep nesting parses and a deep reviver walk or stringify throws a RangeError"
flags: [noStrict]
---*/

var n = 20000, a = [];
for (var i = 0; i < n; i++) a = [a];
var r = [];
try { JSON.stringify(a); } catch (e) { r.push(e instanceof RangeError); }
try { JSON.parse("[".repeat(n) + "]".repeat(n)); } catch (e) { r.push(e instanceof RangeError); }
try { JSON.parse("[".repeat(n) + "]".repeat(n), function(k, v) { return v; }); } catch (e) { r.push(e instanceof RangeError); }
assert.sameValue(String(r.join()), "true,true,true");
