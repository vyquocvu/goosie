// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A string concatenation chain converts each operand as it is evaluated"
---*/

// Each operand is converted with the default hint before the next one is evaluated.
// A conversion that throws stops the chain.
var log = [];
function f(name, v) { log.push(name); return v; }
var o = {valueOf() { log.push("valueOf"); return 1; }, toString() { return "T"; }};
var p = {[Symbol.toPrimitive](hint) { log.push(hint); return 2; }};
var d = new Date(0);
d.toString = () => "D";
function mixed(x) { return x + (x = 2) + ("[" + x + "]"); }
var r = ["a" + f("o", o) + "-" + f("p", p) + d + 10n + "" + 1.5];
try { "a" + f("x", 1) + f("s", Symbol()) + f("y", 2); } catch (e) { r.push(e instanceof TypeError); }
r.push(log.join(), "" + "" + "", "x" + "" + "", mixed(1));
assert.sameValue(r.join("|"), "a1-2D101.5|true|o,valueOf,p,default,x,s||x|3[2]");
