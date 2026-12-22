// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Sums of a[++i] and a[i++] >> k or & k read the elements of an array of 32-bit integers, also when the array changes or the read goes past its end"
---*/

// Arrays this long built from 32-bit integers keep their elements as integers.
function ints() {
	const a = [];
	for (let i = 0; i < 200; i++) {
		a[i] = i % 3 === 0 ? 1 - i : i;
	}
	a[1] = 2147483647;
	a[2] = -2147483648;
	return a;
}
function expectedSum(a, end) {
	let s = 0;
	for (let i = 0; i < end; i++) {
		s = s + a[i];
	}
	return s;
}

function sum(a, n) {
	let s = 0, i = -1;
	while (i < n - 1) {
		s += a[++i];
	}
	return [s, i];
}
function stencil(a, n) {
	let s = 0, i = -1, j = 0, k = 1;
	while (k < n - 1) {
		s = s + a[++i] + a[++j] + a[++k];
	}
	return [s, i, j, k];
}
function expectedStencil(a, n) {
	let s = 0;
	for (let i = 0; i + 2 < n; i++) {
		s = s + a[i] + a[i + 1] + a[i + 2];
	}
	return s;
}
function sumKeepingElement(a, n) {
	let s = 0, i = -1, x;
	while (i < n - 1) {
		s = s + (x = a[++i]);
	}
	return [s, x];
}
function concat(a, n) {
	let s = "", i = -1;
	while (i < n - 1) {
		s += a[++i];
	}
	return s;
}
function sumWhileChanging(a, n, change) {
	let s = 0, i = -1;
	while (i < n - 1) {
		s += a[++i];
		if (i === 100) {
			change(a);
		}
	}
	return s;
}

{
	const a = ints();
	const [s, i] = sum(a, 200);
	assert.sameValue(s, expectedSum(a, 200), "a sum beyond the 32-bit range");
	assert.sameValue(i, 199);
	assert.sameValue(sum(a, 201)[0], NaN, "a read past the end");
	const [s3, i3, j3, k3] = stencil(a, 200);
	assert.sameValue(s3, expectedStencil(a, 200), "a sum through three counters");
	assert.sameValue(i3, 197);
	assert.sameValue(j3, 198);
	assert.sameValue(k3, 199);
	assert.sameValue(stencil(a, 201)[0], NaN, "a read past the end through the third counter");
	const [sx, x] = sumKeepingElement(a, 150);
	assert.sameValue(sx, expectedSum(a, 150));
	assert.sameValue(x, a[149], "the element kept in a variable");
	assert.sameValue(concat(a, 4), "12147483647-2147483648-2", "a string accumulator");
}
{
	const a = ints();
	const want = expectedSum(a, 150) + 0.5 + (expectedSum(a, 200) - expectedSum(a, 151));
	assert.sameValue(sumWhileChanging(a, 200, (a) => { a[150] = 0.5; }), want, "an element that is not an integer");
}
{
	const a = ints();
	let want = expectedSum(a, 160) + "x";
	for (let k = 161; k < 200; k++) {
		want += a[k];
	}
	assert.sameValue(sumWhileChanging(a, 200, (a) => { a[160] = "x"; }), want, "an element that is a string");
}
{
	const a = ints();
	assert.sameValue(sumWhileChanging(a, 200, (a) => { a.length = 120; }), NaN, "a shortened array");
}

function shifts(a, n) {
	const out = [];
	let i = 0, t;
	while (i < n) {
		t = a[i++] >> 3;
		out.push(t);
	}
	return [out, i];
}
function masks(a, n) {
	const out = [];
	let i = 0, t;
	while (i < n) {
		t = a[i++] & 0xff;
		out.push(t);
	}
	return out;
}
function longShifts(a, n) {
	const out = [];
	let i = 0, t;
	while (i < n) {
		t = a[i++] >> 33;
		out.push(t);
	}
	return out;
}
function shiftKeepingElement(a, i) {
	let x;
	const t = (x = a[i++]) >> 3;
	return [t, x, i];
}
function maskIntoCounter(a, i) {
	i = a[i++] & 7;
	return i;
}

{
	const a = ints();
	const [s, i] = shifts(a, 201);
	assert.sameValue(i, 201);
	for (let k = 0; k < 200; k++) {
		assert.sameValue(s[k], a[k] >> 3, "a[" + k + "] >> 3");
	}
	assert.sameValue(s[200], 0, "a shift of a read past the end");
	const m = masks(a, 201);
	for (let k = 0; k < 200; k++) {
		assert.sameValue(m[k], a[k] & 0xff, "a[" + k + "] & 0xff");
	}
	assert.sameValue(m[200], 0, "a mask of a read past the end");
	const l = longShifts(a, 200);
	for (let k = 0; k < 200; k++) {
		assert.sameValue(l[k], a[k] >> 1, "a[" + k + "] >> 33");
	}
	const [t, x, j] = shiftKeepingElement(a, 2);
	assert.sameValue(t, -268435456);
	assert.sameValue(x, -2147483648, "the element kept in a variable");
	assert.sameValue(j, 3);
	assert.sameValue(maskIntoCounter(a, 10), 2, "a result stored into the counter");
}
