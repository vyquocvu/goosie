// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "One-line methods that store to a property of this leave a frozen object and a read-only property unchanged in sloppy mode after stores to other objects"
flags: [noStrict]
---*/

// A method that stores an OR of the property and a global, called through call.
var STATE_B = 4;
function Box(list, state) {
	this.list = list;
	this.state = state;
}
Box.prototype.mark = function() { this.state = this.state | STATE_B; };
var bInts = new Box([10, 20, 30], 0);
bInts.mark();
STATE_B = 8;
bInts.mark();
const frozen = Object.freeze({ state: 1 });
Box.prototype.mark.call(frozen);
assert.sameValue(frozen.state, 1, "a frozen object");

// A method that stores a constant.
var Dir = { NONE: 0, FWD: 1, BWD: 2 };
function Item(state, dir, v1, v2) {
	this.state = state;
	this.dir = dir;
	this.v1 = v1;
	this.v2 = v2;
	this.satisfied = true;
}
Item.prototype.markUnsatisfied = function() { this.satisfied = false; };
const a = new Item(0, Dir.FWD, "L", "R");
for (let i = 0; i < 4; i++) {
	a.markUnsatisfied();
}
const ro = new Item(0, Dir.FWD, "x", "y");
Object.defineProperty(ro, "satisfied", { value: true, writable: false });
ro.markUnsatisfied();
assert.sameValue(ro.satisfied, true, "a read-only property");
