// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Promise.try preserves promise identity and calls the callback before constructing the result"
---*/

// ES2026 §27.2.4.8 creates the promise capability before calling the callback.
// Ekuma follows ECMA-262 #3883. It checks for an object receiver, calls the
// callback, then uses PromiseResolve on success. The pinned Test262 fixture
// expects this to preserve a returned promise whose constructor is the receiver.
// Recheck call order and promise identity when adopting a new edition.
// https://tc39.es/ecma262/2026/multipage/control-abstraction-objects.html#sec-promise.try
// https://github.com/tc39/ecma262/commit/9235b15340da045e06309b24f82c5e0711ad58f9
// https://raw.githubusercontent.com/tc39/test262/2e58f87d8350ad51224617a041c6e041d52f8444/test/built-ins/Promise/try/avoids-wrap.js

const p = Promise.resolve(1);
const same = (Promise.try(() => p) === p);

let nonObjRan = false;
let nonObjErr = "";
try {
	Promise.try.call(null, () => { nonObjRan = true; });
} catch (e) {
	nonObjErr = e.name;
}

let nonCtorRan = false;
let nonCtorErr = "";
try {
	Promise.try.call({}, () => { nonCtorRan = true; });
} catch (e) {
	nonCtorErr = e.name;
}

const order = [];
function C(exec) { order.push("C"); exec(() => {}, () => {}); }
Promise.try.call(C, () => { order.push("cb"); });

assert.sameValue(same, true);
assert.sameValue(nonObjRan, false);
assert.sameValue(nonObjErr, "TypeError");
assert.sameValue(nonCtorRan, true);
assert.sameValue(nonCtorErr, "TypeError");
assert.sameValue(order.join("/"), "cb/C");
