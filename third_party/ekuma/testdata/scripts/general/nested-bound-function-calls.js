// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Nested Function.prototype.bind chains preserve argument order and scale linearly across call, construct, and tail call"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

// Small chains: verify argument ordering, this binding, and new.target.
function collect() {
	"use strict";
	return [this, ...arguments];
}
const b1 = collect.bind("inner", 1, 2).bind("mid").bind("outer", 3, 4);
assertArray(b1(5, 6), ["inner", 1, 2, 3, 4, 5, 6]);

const noArgs = collect.bind("t0").bind("t1").bind("t2");
assertArray(noArgs(9), ["t0", 9]);

function Ctor(...a) {
	this.args = a;
	this.isCtor = (new.target === Ctor);
}
const bc = Ctor.bind(null, "a", "b").bind(null).bind(null, "c");
const inst = new bc("d");
assertArray(inst.args, ["a", "b", "c", "d"]);
assert.sameValue(inst.isCtor, true);

function tailWrapper(fn) {
	"use strict";
	return fn(5, 6);
}
assertArray(tailWrapper(b1), ["inner", 1, 2, 3, 4, 5, 6]);

// Deep chain (5,000 binds * 10 args = 50,000 args) across call, construct, and tail call.
let deep = (...a) => [a.length, a[0], a[1], a[a.length - 2], a[a.length - 1]];
for (let i = 0; i < 5000; i++) {
	deep = deep.bind(null, i, 1, 2, 3, 4, 5, 6, 7, 8, 9);
}
assertArray(deep(99), [50001, 0, 1, 9, 99]);

function deepTailCall(fn) {
	"use strict";
	return fn(99);
}
assertArray(deepTailCall(deep), [50001, 0, 1, 9, 99]);

function DeepCtor(...a) {
	this.summary = [a.length, a[0], a[a.length - 1], new.target === DeepCtor];
}
let deepC = DeepCtor;
for (let i = 0; i < 5000; i++) {
	deepC = deepC.bind(null, i, 1, 2, 3, 4, 5, 6, 7, 8, 9);
}
assertArray(new deepC(88).summary, [50001, 0, 88, true]);
