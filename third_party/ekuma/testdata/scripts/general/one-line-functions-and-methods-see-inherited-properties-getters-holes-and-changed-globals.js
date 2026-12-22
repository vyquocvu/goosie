// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "One-line functions and methods that do arithmetic, read and compare properties, and combine a property of this with a global see strings, inherited properties, getters, holes, NaN, and a changed global"
---*/

function add(a, b) { return a + b; }
function sub(a, b) { return a - b; }
function mul(a, b) { return a * b; }
function getVal(o) { return o.v; }
function cmpLt(a, b) { return a.v < b.v; }
function cmpGe(a, b) { return a.v >= b.v; }

var STATE_A = 1;
var STATE_B = 4;
var STATE_NOT_B = ~STATE_B;
var proto = { v: 99 };
var obj1 = Object.create(proto);
var obj2 = { v: 10 };
var obj3 = { v: 20 };
var getterObj = { get v() { return 77; } };

function Box(list, state) {
	this.list = list;
	this.state = state;
}
Box.prototype.size = function() { return this.list.length; };
Box.prototype.at = function(i) { return this.list[i]; };
Box.prototype.reset = function() { this.state = STATE_A; };
Box.prototype.mark = function() { this.state = this.state | STATE_B; };
Box.prototype.unmark = function() { this.state = this.state & STATE_NOT_B; };

var bInts = new Box([10, 20, 30], 0);
var bNums = new Box([1.5, 2.5], 0);
var bMixed = new Box(["a", , "c"], 0);

let acc = 0;
for (let i = 0; i < 4; i++) {
	acc += add(2, 3);
	acc += sub(10, 4);
	acc += mul(2, 3);
	acc += getVal(obj2);
	acc += bInts.size();
	acc += bInts.at(1);
	acc += bNums.at(0);
}
bInts.reset();
const s1 = bInts.state;
bInts.mark();
const s2 = bInts.state;
bInts.unmark();
const s3 = bInts.state;
STATE_B = 8;
bInts.mark();
const s4 = bInts.state;

assert.sameValue(acc, 206, "the sum of the calls in the loop");
assert.sameValue(add("a", "b"), "ab", "an addition of strings");
assert.sameValue(getVal(obj1), 99, "an inherited property");
assert.sameValue(getVal(getterObj), 77, "a getter");
assert.sameValue(bMixed.at(0), "a", "an element of an array with a hole");
assert.sameValue(bMixed.at(1), undefined, "a hole");
assert.sameValue(cmpLt(obj2, obj3), true, "a less-than comparison that holds");
assert.sameValue(cmpLt(obj3, obj2), false, "a less-than comparison that does not hold");
assert.sameValue(cmpGe(obj2, obj2), true, "a greater-than-or-equal comparison of equal values");
assert.sameValue(cmpLt({ v: NaN }, obj2), false, "a comparison of NaN");
assert.sameValue(s1, 1, "the state after a store of a global");
assert.sameValue(s2, 5, "the state after an OR with a global");
assert.sameValue(s3, 1, "the state after an AND with a global");
assert.sameValue(s4, 9, "the state after an OR with a changed global");
