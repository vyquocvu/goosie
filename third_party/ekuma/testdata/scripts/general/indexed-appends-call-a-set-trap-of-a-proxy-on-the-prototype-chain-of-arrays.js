// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Stores and pushes that append to arrays after other appends call the set trap of a proxy put on the prototype chain of Array.prototype in between"
flags: [noRepeat]
noRepeatReason: "it leaves a proxy on the prototype chain of Array.prototype"
---*/

function literal(a, value) { a[1] = value; }
function indexed(a, i, value) { a[i] = value; }
function push(a, value) { return a.push(value); }
function one() { const a = []; a.push(0); return a; }
literal(one(), 9);
indexed(one(), 1, 9);
push(one(), 9);
const a = one(), b = one(), c = one();
let seen = 0;
function record(value) {
	if (this === a || this === b || this === c) seen = 10 * seen + value;
}
Object.setPrototypeOf(Array.prototype, new Proxy(Object.prototype, {
	set(target, key, value, receiver) {
		if (key !== "1") return Reflect.set(target, key, value, receiver);
		record.call(receiver, value);
		return true;
	}
}));
literal(a, 2);
indexed(b, 1, 3);
assert.sameValue(seen, 23, "the trap called by the stores");
assert.sameValue(push(c, 4), 2, "the result of push");
assert.sameValue(seen, 234, "the trap called by push");
assert.sameValue(c.length, 2, "the length after push");
assert.sameValue(Object.hasOwn(a, 1), false, "an element stored with a literal index");
assert.sameValue(Object.hasOwn(b, 1), false, "an element stored with an index in a variable");
assert.sameValue(Object.hasOwn(c, 1), false, "an element pushed");
