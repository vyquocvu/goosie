// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Constructors that call this.init.apply(this, arguments) see changes to their prototype and init method, and pass every argument"
---*/

function C() { this.init.apply(this, arguments); }
C.prototype = { init() { this.x = 1; } };
assert.sameValue(new C().x, 1, "before the prototype is replaced");
C.prototype = { init() { this.x = 2; } };
assert.sameValue(new C().x, 2, "after the prototype is replaced");

function C1() { this.init.apply(this, arguments); }
C1.prototype.init = function () { this.x = 10; };
function C2() { this.init.apply(this, arguments); }
C2.prototype.init = function () { this.x = 20; };
new C2();
function make(K) { return new K(); }
assert.sameValue(make(C1).x, 10, "the first of two constructors at one site");
assert.sameValue(make(C2).x, 20, "the second of two constructors at one site");

// The init method has more parameters than the frame of the caller has registers.
function Many() { this.init.apply(this, arguments); }
Many.prototype.init = function (a, b, c, d, e, f, g, h, i, j, k, l) {
	this.sum = [a, b, c, d, e, f, g, h, i, j, k, l].join(",");
};
assert.sameValue(new Many(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12).sum, "1,2,3,4,5,6,7,8,9,10,11,12", "twelve arguments");

function RetThis() { this.init.apply(this, arguments); return this; }
RetThis.prototype.init = function (v) { this.v = v; return { wrong: true }; };
const inst = new RetThis(99);
assert.sameValue(inst instanceof RetThis, true, "a constructor that returns this after an init method that returns an object");
assert.sameValue(inst.v, 99, "the property set by the init method");
assert.sameValue("wrong" in inst, false, "the object returned by the init method");

function ManyExtra() { this.init.apply(this, arguments); }
ManyExtra.prototype.init = function (a, b, ...rest) {
	this.length = arguments.length;
	this.a = a;
	this.b = b;
	this.rest = rest;
};
new ManyExtra(0, 1);
const extra = new ManyExtra(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11);
assert.sameValue(extra.length, 12, "the length of the arguments of an init method with a rest parameter");
assert.sameValue(extra.a, 0, "the first parameter before a rest parameter");
assert.sameValue(extra.b, 1, "the second parameter before a rest parameter");
assert.sameValue(extra.rest.join(), "2,3,4,5,6,7,8,9,10,11", "a rest parameter");

function StrictC() { "use strict"; this.init.apply(this, arguments); }
StrictC.prototype.init = function () {
	try {
		void StrictC.arguments;
		this.res = "no-throw";
	} catch (e) {
		this.res = e.name;
	}
};
new StrictC(1, 2);
assert.sameValue(new StrictC(3, 4).res, "TypeError", "the arguments property of a strict constructor");

function NullProto() { this.init.apply(this, arguments); }
NullProto.prototype.init = function (x) { this.x = x; };
new NullProto(1);
NullProto.prototype = null;
let nullProtoError = "no-throw";
try {
	new NullProto(2);
} catch (e) {
	nullProtoError = e.name;
}
assert.sameValue(nullProtoError, "TypeError", "a null prototype");

let proxyGets = 0;
function ProxyProto() { this.init.apply(this, arguments); }
ProxyProto.prototype.init = function (x) { this.x = x; };
new ProxyProto(1);
ProxyProto.prototype = new Proxy({ init(x) { this.x = "p:" + x; } }, {
	get(t, k, r) {
		if (k === "init") {
			proxyGets++;
		}
		return Reflect.get(t, k, r);
	}
});
assert.sameValue(new ProxyProto(2).x, "p:2", "a proxy prototype");
assert.sameValue(proxyGets, 1, "the reads of init through a proxy prototype");

function MutInit() { this.init.apply(this, arguments); }
MutInit.prototype.init = function (x) { this.x = "a:" + x; };
new MutInit(1);
MutInit.prototype.init = function (x) { this.x = "b:" + x; };
assert.sameValue(new MutInit(2).x, "b:2", "a replaced init method");
Object.defineProperty(MutInit.prototype, "init", {
	get() { return function (x) { this.x = "g:" + x; }; }
});
assert.sameValue(new MutInit(3).x, "g:3", "an init getter");
