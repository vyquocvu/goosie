// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array concat copies packed integers and fractions into arrays of either kind"
---*/

// An emptied fractional array returned by a subclass's species.
let dst1 = [];
for (let i = 0; i < 200; i++) dst1.push(i + 0.5);
dst1.length = 0;

let srcInts = [];
for (let i = 0; i < 200; i++) srcInts.push(i);

class A1 extends Array {
	static get [Symbol.species]() { return function() { return dst1; }; }
}
let a1 = new A1();
for (let i = 0; i < 200; i++) a1.push(i);
let r1 = a1.concat();
r1[50] = 50.5;

// An emptied fractional array returned by Array's species.
let dst2 = [];
for (let i = 0; i < 200; i++) dst2.push(i + 0.5);
dst2.length = 0;
const origSpecies = Object.getOwnPropertyDescriptor(Array, Symbol.species);
Object.defineProperty(Array, Symbol.species, { value: function() { return dst2; }, configurable: true });
let r2 = srcInts.concat();

// A fractional array followed by an integer array.
let srcNums150 = [];
for (let i = 0; i < 150; i++) srcNums150.push(i + 0.5);
Object.defineProperty(Array, Symbol.species, origSpecies);
let r3 = srcNums150.concat(srcInts);

// An emptied integer array returned by Array's species.
let dst4 = [];
for (let i = 0; i < 200; i++) dst4.push(i);
dst4.length = 0;
let srcNums = [];
for (let i = 0; i < 200; i++) srcNums.push(i + 0.25);
Object.defineProperty(Array, Symbol.species, { value: function() { return dst4; }, configurable: true });
let r4 = srcNums.concat();
Object.defineProperty(Array, Symbol.species, origSpecies);

assert.sameValue([r1.length, r1[0], r1[50], r1[199]].join(), "200,0,50.5,199");
assert.sameValue([r2.length, r2[0], r2[1], r2[199]].join(), "200,0,1,199");
assert.sameValue([r3.length, r3[0], r3[149], r3[150], r3[349]].join(), "350,0.5,149.5,0,199");
assert.sameValue([r4.length, r4[0], r4[199]].join(), "200,0.25,199.25");
