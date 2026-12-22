// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "One-line methods that store a constant to this, or test and select properties of this against globals, see NaN properties and a changed property of a global object"
---*/

var MASK_HELD = 4;
var STATE_SUSP = 2;
var Dir = { NONE: 0, FWD: 1, BWD: 2 };

function Item(state, dir, v1, v2) {
	this.state = state;
	this.dir = dir;
	this.v1 = v1;
	this.v2 = v2;
	this.satisfied = true;
}
Item.prototype.markUnsatisfied = function() { this.satisfied = false; };
Item.prototype.isHeldOrSusp = function() {
	return (this.state & MASK_HELD) != 0 || (this.state == STATE_SUSP);
};
Item.prototype.isSatisfied = function() { return this.dir != Dir.NONE; };
Item.prototype.select = function() {
	return (this.dir == Dir.FWD) ? this.v1 : this.v2;
};

const a = new Item(0, Dir.FWD, "L", "R");
const b = new Item(MASK_HELD, Dir.BWD, "L2", "R2");
const c = new Item(STATE_SUSP, Dir.NONE, "L3", "R3");
for (let i = 0; i < 4; i++) {
	a.markUnsatisfied();
	a.isHeldOrSusp(); b.isHeldOrSusp(); c.isHeldOrSusp();
	a.isSatisfied(); b.isSatisfied(); c.isSatisfied();
	a.select(); b.select();
}

const nanItem = new Item(NaN, NaN, "n1", "n2");
assert.sameValue(a.satisfied, false, "a stored constant");
assert.sameValue(a.isHeldOrSusp(), false, "a state of neither");
assert.sameValue(b.isHeldOrSusp(), true, "a state in the mask");
assert.sameValue(c.isHeldOrSusp(), true, "a state equal to the global");
assert.sameValue(nanItem.isHeldOrSusp(), false, "a NaN state");
assert.sameValue(a.isSatisfied(), true, "a direction other than none");
assert.sameValue(c.isSatisfied(), false, "the direction none");
assert.sameValue(nanItem.isSatisfied(), true, "a NaN direction");
assert.sameValue(a.select(), "L", "the forward direction");
assert.sameValue(b.select(), "R2", "the backward direction");
assert.sameValue(nanItem.select(), "n2", "a NaN direction selects the second value");

Dir.FWD = 99;
assert.sameValue(a.select(), "R", "the old forward direction after a change of the global");
assert.sameValue(b.select(), "R2", "the backward direction after a change of the global");
