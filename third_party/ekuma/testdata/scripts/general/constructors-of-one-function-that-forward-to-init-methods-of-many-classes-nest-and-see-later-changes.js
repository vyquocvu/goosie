// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Constructors made by one function that forward their arguments to init methods construct nested instances and more than eight classes, and see a replaced init method and a setter added to the prototype"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

var Class = {
	create: function() {
		return function() {
			this.initialize.apply(this, arguments);
		};
	}
};

var Vec = Class.create();
Vec.prototype = {
	x: 0, y: 0, z: 0,
	initialize: function(x, y, z) {
		this.x = (x ? x : 0);
		this.y = (y ? y : 0);
		this.z = (z ? z : 0);
	}
};

var Col = Class.create();
Col.prototype = {
	r: 0, g: 0, b: 0,
	initialize: function(r, g, b) {
		if (!r) r = 0.5;
		if (!g) g = 0.5;
		if (!b) b = 0.5;
		this.r = r;
		this.g = g;
		this.b = b;
	}
};

var Holder = Class.create();
Holder.prototype = {
	initialize: function(v) {
		this.inner = new Vec(v, v + 1, v + 2);
	}
};

// More than eight classes of one function.
var extras = [];
for (var k = 0; k < 10; k++) {
	var C = Class.create();
	C.prototype = { initialize: function(a) { this.a = a; } };
	extras.push(C);
}

var out = [];
for (var i = 0; i < 3; i++) {
	var v1 = new Vec(1, 0, 3);
	var c1 = new Col(0, 2, 0);
	var h1 = new Holder(4);
	out.push([v1.x, v1.y, v1.z]);
	out.push([c1.r, c1.g, c1.b]);
	out.push([h1.inner.x, h1.inner.z]);
}
var sum = 0;
for (var k = 0; k < extras.length; k++) {
	sum += new extras[k](k + 1).a;
}
Vec.prototype.initialize = function(x) { this.x = x * 10; };
var v2 = new Vec(5);
var setterHit = 0;
Object.defineProperty(Col.prototype, "r", {
	set: function(val) { setterHit += val; },
	get: function() { return setterHit; },
	configurable: true,
});
var c2 = new Col(7, 2, 3);

assertArray(out[0], [1, 0, 3]);
assertArray(out[1], [0.5, 2, 0.5]);
assertArray(out[2], [4, 6]);
assert.sameValue(sum, 55, "the sum of the instances of the ten classes");
assert.sameValue(v2.x, 50, "a replaced init method");
assert.sameValue(setterHit, 7, "the value passed to the setter on the prototype");
assert.sameValue(c2.g, 2, "a property stored after the setter");
