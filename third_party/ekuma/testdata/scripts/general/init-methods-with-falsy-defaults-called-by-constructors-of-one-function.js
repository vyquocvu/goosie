// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Constructors made by one function call the init methods of their own prototypes, which default falsy arguments, and see later changes to them"
---*/

function makeClass() {
	return function () { this.initialize.apply(this, arguments); };
}
const Vector = makeClass();
Vector.prototype = {
	initialize(x, y, z) {
		this.x = (x ? x : 0);
		this.y = (y ? y : 0);
		this.z = (z ? z : 0);
	}
};
const Color = makeClass();
Color.prototype = {
	initialize(r, g, b) {
		if (!r) r = 0.5;
		if (!g) g = 0.5;
		if (!b) b = 0.5;
		this.r = r;
		this.g = g;
		this.b = b;
	}
};
const Item = makeClass();
Item.prototype = {
	initialize(a, b) {
		this.a = a || 10;
		this.b = b || "d";
	}
};

let v, c, it;
for (let i = 0; i < 4; i++) {
	v = new Vector(0, -0, NaN);
	c = new Color("", false, null);
	it = new Item(undefined, 0n);
}
assert.sameValue(v.x, 0, "a zero");
assert.sameValue(v.y, 0, "a negative zero");
assert.sameValue(v.z, 0, "NaN");
assert.sameValue(c.r, 0.5, "an empty string");
assert.sameValue(c.g, 0.5, "false");
assert.sameValue(c.b, 0.5, "null");
assert.sameValue(it.a, 10, "undefined");
assert.sameValue(it.b, "d", "a zero BigInt");

const v2 = new Vector(1, 2, 3);
const c2 = new Color(0.1, 0.2, 0.3);
const it2 = new Item(7, "ok");
assert.sameValue(v2.x, 1, "a truthy x");
assert.sameValue(v2.y, 2, "a truthy y");
assert.sameValue(v2.z, 3, "a truthy z");
assert.sameValue(c2.r, 0.1, "a truthy r");
assert.sameValue(c2.g, 0.2, "a truthy g");
assert.sameValue(c2.b, 0.3, "a truthy b");
assert.sameValue(it2.a, 7, "a truthy a");
assert.sameValue(it2.b, "ok", "a truthy b of an item");

Vector.prototype.initialize = function (x) { this.x = x + 100; };
assert.sameValue(new Vector(5).x, 105, "a replaced init method");
let applyCalled = 0;
Vector.prototype.initialize.apply = function (t, args) {
	applyCalled++;
	t.x = args[0] + 200;
};
assert.sameValue(new Vector(5).x, 205, "an init method with its own apply");
assert.sameValue(applyCalled, 1, "the calls of the own apply");
