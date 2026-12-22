// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.map keeps holes, sees inherited elements and the changes that its callback makes to the array, defines the elements of its result and creates the result with the species constructor"
---*/

// The elements that expected lacks are holes.
function assertElements(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(Object.hasOwn(actual, i), Object.hasOwn(expected, i));
		assert.sameValue(actual[i], expected[i]);
	}
}
function elements(n, f) {
	const a = [];
	for (let i = 0; i < n; i++) {
		const v = f(i);
		if (v !== hole) {
			a[i] = v;
		}
	}
	a.length = n;
	return a;
}
const hole = {};
function ints(n) {
	return elements(n, (i) => i);
}

for (const n of [8, 200]) {
	assertElements(ints(n).map((v) => v + 1), elements(n, (i) => i + 1));
	assertElements(ints(n).map((v) => v / 2), elements(n, (i) => i / 2));
	assertElements(ints(n).map((v) => v % 3 ? v : "s"), elements(n, (i) => i % 3 ? i : "s"));
	assertElements(ints(n).map((v) => v === 1 ? -0 : v), elements(n, (i) => i === 1 ? -0 : i));
	assertElements(ints(n).map((v) => v === n - 1 ? "s" : v / 2), elements(n, (i) => i === n - 1 ? "s" : i / 2));
}
{
	const a = ints(200);
	delete a[0];
	delete a[100];
	a.length = 250;
	assertElements(a.map((v) => v * 2), elements(250, (i) => i === 0 || i === 100 || i >= 200 ? hole : i * 2));
	const small = ints(8);
	delete small[2];
	small.length = 10;
	assertElements(small.map((v) => v * 2), elements(10, (i) => i === 2 || i >= 8 ? hole : i * 2));
}
{
	// The callback adds elements that the array did not hold when map started.
	const a = ints(200);
	a.length = 300;
	assertElements(a.map((v, i, a) => {
		if (i === 0) {
			for (let j = 200; j < 300; j++) {
				a[j] = j;
			}
		}
		return v;
	}), ints(300));
}
{
	const a = [];
	a[5] = 2;
	a[3000] = 1;
	assertElements(a.map((v) => v + 1), elements(3001, (i) => i === 5 ? 3 : i === 3000 ? 2 : hole));
}
{
	const a = ints(200);
	delete a[10];
	delete a[20];
	Array.prototype[10] = 1000;
	try {
		assertElements(a.map((v) => v + 1), elements(200, (i) => i === 10 ? 1001 : i === 20 ? hole : i + 1));
	} finally {
		delete Array.prototype[10];
	}
}

// The callback for the element from (0 by default) of ints(n) (200 by default) makes the change,
// after which the result has the elements that at returns, passed to f.
const changes = [
	{ change: (a) => { delete a[5]; }, at: (i) => i === 5 ? hole : i },
	{ change: (a) => { a[5] = "five"; }, at: (i) => i === 5 ? "five" : i },
	{ change: (a) => { a[7] = 0.5; }, at: (i) => i === 7 ? 0.5 : i },
	{ change: (a) => { a.push(1, 2, 3); }, at: (i) => i },
	{ change: (a) => { a.length = 5; }, at: (i) => i < 5 ? i : hole },
	{ change: (a) => { a.length = 20; }, from: 10, at: (i) => i < 20 ? i : hole },
	{ change: (a) => { a.length = 20; a[30] = "x"; }, from: 10, at: (i) => i < 20 ? i : i === 30 ? "x" : hole },
	{ change: (a) => { a.length = 300; }, n: 2000, at: (i) => i < 300 ? i : hole },
	{ change: (a) => { delete a[5]; }, n: 2000, at: (i) => i === 5 ? hole : i },
];
for (const { change, from = 0, n = 200, at } of changes) {
	for (const f of [(v) => v, (v) => v / 2]) {
		let calls = 0;
		const r = ints(n).map((v, i, a) => {
			calls++;
			if (i === from) {
				change(a);
			}
			return f(v);
		});
		assertElements(r, elements(n, (i) => {
			const v = at(i);
			return v === hole ? hole : f(v);
		}));
		assert.sameValue(calls, Object.keys(r).length);
	}
}
{
	const a = ints(200);
	delete a[50];
	assertElements(a.map((v, i, a) => {
		if (i === 0) {
			a[50] = 7;
		}
		return v;
	}), elements(200, (i) => i === 50 ? 7 : i));
}
{
	let calls = 0;
	const a = ints(200);
	const h = ints(200);
	delete h[1];
	Object.defineProperty(Array.prototype, 3, {
		configurable: true,
		get() { return -1; },
		set() { calls++; },
	});
	try {
		const r = a.map((v) => v);
		assert.sameValue(calls, 0);
		assert.sameValue(Object.hasOwn(r, 3), true);
		assert.sameValue(r[3], 3);
		const rh = h.map((v) => v);
		assert.sameValue(calls, 0);
		assert.sameValue(Object.hasOwn(rh, 1), false);
		assert.sameValue(Object.hasOwn(rh, 3), true);
		assert.sameValue(rh[3], 3);
	} finally {
		delete Array.prototype[3];
	}
}
{
	class Sub extends Array {}
	const s = Sub.from(ints(200)).map((v) => v + 1);
	assert.sameValue(Object.getPrototypeOf(s), Sub.prototype);
	assertElements(s, elements(200, (i) => i + 1));

	const a = ints(200);
	a.constructor = { [Symbol.species]: function (n) { this.n = n; } };
	const r = a.map((v) => v + 1);
	assert.sameValue(Array.isArray(r), false);
	assert.sameValue(r.n, 200);
	assert.sameValue(r[0], 1);
	assert.sameValue(r[199], 200);

	const species = Object.getOwnPropertyDescriptor(Array, Symbol.species);
	Object.defineProperty(Array, Symbol.species, {
		configurable: true,
		get() { return function (n) { this.made = n; }; },
	});
	try {
		const r = ints(200).map((v) => v);
		assert.sameValue(Array.isArray(r), false);
		assert.sameValue(r.made, 200);
		assert.sameValue(r[199], 199);
	} finally {
		Object.defineProperty(Array, Symbol.species, species);
	}

	const ctor = Array.prototype.constructor;
	const reread = {
		get [Symbol.species]() {
			throw new Error("the constructor is read again");
		},
	};
	const m = ints(200).map((v, i) => {
		if (i === 0) {
			Array.prototype.constructor = reread;
		}
		return v;
	});
	Array.prototype.constructor = ctor;
	assert.sameValue(Array.isArray(m), true);
	assertElements(m, ints(200));

	// The same after a hole that the callback makes.
	const mh = ints(200).map((v, i, a) => {
		if (i === 0) {
			Array.prototype.constructor = reread;
			delete a[5];
		}
		return v;
	});
	Array.prototype.constructor = ctor;
	assert.sameValue(Array.isArray(mh), true);
	assertElements(mh, elements(200, (i) => i === 5 ? hole : i));
}

{
	// A nested map can reuse discarded storage while the outer map is
	// changing element types. A hole ends the outer map's dense prefix.
	const source = Array(65537).fill(1);
	const marker = {};
	const result = source.map((v, i) => {
		if (i === 1000) return -0;
		if (i === 2000) return marker;
		if (i === 3000) {
			const nested = source.map(() => marker);
			nested[2000] = null;
			delete source[4000];
		}
		return i;
	});
	source.map(() => null);
	assert.sameValue(result[0], 0);
	assert.sameValue(result[1000], -0);
	assert.sameValue(result[2000], marker);
	assert.sameValue(Object.hasOwn(result, 4000), false);
	assert.sameValue(result[4001], 4001);
	assert.sameValue(result[65536], 65536);
}
