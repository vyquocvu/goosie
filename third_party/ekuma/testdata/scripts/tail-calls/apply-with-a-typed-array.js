// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "tail-position apply with a TypedArray matches non-tail apply across all tailTypedArray branches"
flags: [onlyStrict]
---*/

function fmt(v) {
	if (Object.is(v, -0)) return "-0";
	return String(v);
}

function g() {
	var out = [String(arguments.length)];
	for (var i = 0; i < arguments.length; i++) {
		out.push(fmt(arguments[i]));
	}
	return out.join(",");
}

function tail(a) { return g.apply(null, a); }
function reflectTail(a) { return Reflect.apply(g, null, a); }
function nonTail(a) { var r = g.apply(null, a); return r; }

function check(mk, expected) {
	var gotNonTail = nonTail(mk());
	var gotTail = tail(mk());
	var gotReflect = reflectTail(mk());
	assert.sameValue(gotNonTail, expected);
	assert.sameValue(gotTail, gotNonTail);
	assert.sameValue(gotReflect, gotNonTail);
}

// Plain Uint8Array and Float64Array with NaN and -0 (shortcut path).
check(() => new Uint8Array([1, 2, 3]), "3,1,2,3");
check(() => new Float64Array([NaN, -0, 1.5]), "3,NaN,-0,1.5");

// BigInt64Array (excluded from shortcut).
check(() => new BigInt64Array([5n, -1n]), "2,5,-1");

// Own length property of 2 on an array of 3.
check(() => {
	var a = new Uint8Array([1, 2, 3]);
	Object.defineProperty(a, "length", { value: 2 });
	return a;
}, "2,1,2");

// Subclass whose length getter returns 2.
class SubTypedArray extends Uint8Array {
	get length() { return 2; }
}
check(() => new SubTypedArray([7, 8, 9]), "2,7,8");

// %TypedArray%.prototype length getter replaced, then restored.
var taProto = Object.getPrototypeOf(Uint8Array.prototype);
var savedLength = Object.getOwnPropertyDescriptor(taProto, "length");
Object.defineProperty(taProto, "length", {
	get() { return 1; },
	configurable: true,
});
try {
	check(() => new Uint8Array([4, 5, 6]), "1,4");
} finally {
	Object.defineProperty(taProto, "length", savedLength);
}
check(() => new Uint8Array([4, 5, 6]), "3,4,5,6");

// Detached buffer.
check(() => {
	var a = new Uint8Array([1, 2, 3]);
	a.buffer.transfer();
	return a;
}, "0");

// Length-tracking array whose buffer was resized.
check(() => {
	var b = new ArrayBuffer(2, { maxByteLength: 4 });
	var a = new Uint8Array(b);
	b.resize(4);
	a[0] = 10;
	a[3] = 20;
	return a;
}, "4,10,0,0,20");
