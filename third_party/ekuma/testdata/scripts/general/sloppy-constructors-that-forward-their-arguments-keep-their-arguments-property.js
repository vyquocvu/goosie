// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The arguments property of a sloppy constructor that calls this.init.apply(this, arguments) has the arguments of the construction"
flags: [noStrict]
---*/

function Legacy0() { this.init.apply(this, arguments); }
Legacy0.prototype.init = function () {
	this.res = [Legacy0.arguments.length, Legacy0.arguments[0], Legacy0.arguments[1]];
};
function makeL0(x, y) { return new Legacy0(x, y); }
makeL0(10, 20);
const r0 = makeL0(30, 40).res;
assert.sameValue(r0[0], 2, "the length without parameters");
assert.sameValue(r0[1], 30, "the first argument without parameters");
assert.sameValue(r0[2], 40, "the second argument without parameters");

function Legacy1(a) { this.init.apply(this, arguments); }
Legacy1.prototype.init = function () {
	this.res = [Legacy1.arguments.length, Legacy1.arguments[0], Legacy1.arguments[1], Legacy1.arguments[2]];
};
function makeL1(a, b, c) { return new Legacy1(a, b, c); }
makeL1(1, 2, 3);
const r1 = makeL1(4, 5, 6).res;
assert.sameValue(r1[0], 3, "the length with one parameter");
assert.sameValue(r1[1], 4, "the first argument with one parameter");
assert.sameValue(r1[2], 5, "the second argument with one parameter");
assert.sameValue(r1[3], 6, "the third argument with one parameter");

function LegacyMany() { this.init.apply(this, arguments); }
LegacyMany.prototype.init = function () {
	this.res = [LegacyMany.arguments.length, LegacyMany.arguments[0], LegacyMany.arguments[11]];
};
new LegacyMany(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11);
const rMany = new LegacyMany(10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21).res;
assert.sameValue(rMany[0], 12, "the length of twelve arguments");
assert.sameValue(rMany[1], 10, "the first of twelve arguments");
assert.sameValue(rMany[2], 21, "the last of twelve arguments");
