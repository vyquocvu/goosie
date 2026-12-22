// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array.prototype.reduce, reduceRight, sort and flatMap read elements of each kind, skip holes, see inherited elements and see the changes that callbacks and getters make to the array"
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
const kinds = [
	(i) => i,
	(i) => i + 0.5,
	(i) => i % 4 ? i : "s" + i,
];

// The visits of reduce and reduceRight, in order.
function visits(a, reduce) {
	const seen = [];
	a[reduce]((acc, v, i) => {
		seen.push(i, v);
		return acc;
	}, 0);
	return seen;
}
function expectedVisits(f, indices) {
	const seen = [];
	for (const i of indices) {
		seen.push(i, f(i));
	}
	return seen;
}
function range(from, to) {
	const r = [];
	for (let i = from; i < to; i++) {
		r.push(i);
	}
	return r;
}

for (const f of kinds) {
	const a = elements(200, f);
	assertElements(visits(a, "reduce"), expectedVisits(f, range(0, 200)));
	assertElements(visits(a, "reduceRight"), expectedVisits(f, range(0, 200).reverse()));
	assert.sameValue(a.reduce((acc, v) => acc + v), a.slice(1).reduce((acc, v) => acc + v, f(0)));

	const h = elements(200, (i) => i < 2 || i === 100 || i === 199 ? hole : f(i));
	assert.sameValue(h.reduce((acc) => acc), f(2), "the first element after holes");
	assert.sameValue(h.reduceRight((acc) => acc), f(198), "the last element before holes");
	const indices = range(2, 199).filter((i) => i !== 100);
	assertElements(visits(h, "reduce"), expectedVisits(f, indices));
	assertElements(visits(h, "reduceRight"), expectedVisits(f, indices.reverse()));

	Array.prototype[0] = "p0";
	Array.prototype[100] = "p100";
	try {
		assert.sameValue(h.reduce((acc) => acc), "p0", "an inherited first element");
		const g = (i) => i === 0 ? "p0" : i === 100 ? "p100" : f(i);
		assertElements(visits(h, "reduce"), expectedVisits(g, [0].concat(range(2, 199))));
	} finally {
		delete Array.prototype[0];
		delete Array.prototype[100];
	}

	const seen = [];
	elements(200, f).reduce((acc, v, i, a) => {
		if (i === 1) {
			delete a[50];
			a[60] = 0.5;
			a.length = 100;
		}
		seen.push(i, v);
		return acc;
	}, 0);
	const g = (i) => i === 60 ? 0.5 : f(i);
	assertElements(seen, expectedVisits(g, range(0, 100).filter((i) => i !== 50)));

	const seenRight = [];
	elements(200, f).reduceRight((acc, v, i, a) => {
		if (i === 199) {
			delete a[50];
			a[60] = 0.5;
		}
		seenRight.push(i, v);
		return acc;
	}, 0);
	assertElements(seenRight, expectedVisits(g, range(0, 200).filter((i) => i !== 50).reverse()));
}

// Numbers come before strings.
function compare(x, y) {
	if (typeof x !== typeof y) {
		return typeof x === "number" ? -1 : 1;
	}
	return x < y ? -1 : x > y ? 1 : 0;
}
for (const f of kinds) {
	const numbers = [];
	const strings = [];
	for (let i = 0; i < 200; i++) {
		const v = f(i);
		(typeof v === "number" ? numbers : strings).push(v);
	}
	strings.sort();
	assertElements(elements(200, (i) => f(199 - i)).sort(compare), numbers.concat(strings));
}
{
	const a = elements(200, (i) => 199 - i);
	delete a[10];
	delete a[20];
	const want = range(0, 200).filter((v) => v !== 189 && v !== 179);
	want.length = 200;
	assertElements(a.sort((x, y) => x - y), want);
}
{
	const a = elements(200, (i) => 199 - i);
	delete a[1];
	Object.defineProperty(Array.prototype, 1, {
		configurable: true,
		get() {
			delete a[150];
			a[160] = 0.5;
			return -1;
		},
		set(v) {
			Object.defineProperty(this, 1, { value: v, writable: true, enumerable: true, configurable: true });
		},
	});
	try {
		a.sort((x, y) => x - y);
	} finally {
		delete Array.prototype[1];
	}
	const want = [-1, 0, 0.5].concat(range(1, 200).filter((v) => v !== 198 && v !== 49 && v !== 39));
	want.length = 200;
	assertElements(a, want);
}

for (const f of kinds) {
	assertElements(elements(200, f).flatMap((v) => [v, v]), elements(400, (i) => f(i >> 1)));
	assertElements(elements(200, f).flatMap((v) => v), elements(200, f));
	const h = elements(200, (i) => i === 5 ? hole : f(i));
	assertElements(h.flatMap((v) => [v]), range(0, 200).filter((i) => i !== 5).map(f));
	Array.prototype[5] = "p5";
	try {
		assertElements(h.flatMap((v) => [v]), elements(200, (i) => i === 5 ? "p5" : f(i)));
	} finally {
		delete Array.prototype[5];
	}
	const r = elements(200, f).flatMap((v, i, a) => {
		if (i === 0) {
			delete a[10];
			a[20] = 0.5;
			a.length = 100;
		}
		return [v];
	});
	assertElements(r, range(0, 100).filter((i) => i !== 10).map((i) => i === 20 ? 0.5 : f(i)));
}
