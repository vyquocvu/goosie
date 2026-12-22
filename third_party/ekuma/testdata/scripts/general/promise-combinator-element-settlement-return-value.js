// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Promise combinator element settlement functions return the completion value of capability [[Resolve]] or [[Reject]]"
---*/

function makeCustomPromise(resolveResult, rejectResult, opts) {
	const resolveCalls = [];
	const rejectCalls = [];
	const throwOnResolve = opts && opts.throwOnResolve;
	const throwOnReject = opts && opts.throwOnReject;

	function CustomPromise(executor) {
		executor(
			function (v) {
				resolveCalls.push(v);
				if (throwOnResolve) {
					throw resolveResult;
				}
				return resolveResult;
			},
			function (r) {
				rejectCalls.push(r);
				if (throwOnReject) {
					throw rejectResult;
				}
				return rejectResult;
			}
		);
	}
	CustomPromise.resolve = function (v) {
		return v;
	};

	return {
		Ctor: CustomPromise,
		resolveCalls,
		rejectCalls,
	};
}

function makeThenable() {
	const record = {
		onFulfilled: undefined,
		onRejected: undefined,
	};
	record.thenable = {
		then(onFulfilled, onRejected) {
			record.onFulfilled = onFulfilled;
			record.onRejected = onRejected;
		},
	};
	return record;
}

// Promise.all: single-element
{
	const sentinel = { kind: "all-single" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.all.call(Ctor, [t0.thenable]);

	assert.sameValue(resolveCalls.length, 0);
	assert.sameValue(t0.onFulfilled(42), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(Array.isArray(resolveCalls[0]), true);
	assert.sameValue(resolveCalls[0].length, 1);
	assert.sameValue(resolveCalls[0][0], 42);

	// Duplicate call returns undefined without calling resolve again.
	assert.sameValue(t0.onFulfilled(99), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.all: multi-element settled out of order
{
	const sentinel = Symbol("all-multi");
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	const t2 = makeThenable();
	Promise.all.call(Ctor, [t0.thenable, t1.thenable, t2.thenable]);

	assert.sameValue(t1.onFulfilled("b"), undefined);
	assert.sameValue(resolveCalls.length, 0);
	assert.sameValue(t1.onFulfilled("b-dup"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t0.onFulfilled("a"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t2.onFulfilled("c"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(resolveCalls[0].join(","), "a,b,c");

	assert.sameValue(t2.onFulfilled("c-dup"), undefined);
	assert.sameValue(t0.onFulfilled("a-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettled: single-element fulfilled
{
	const sentinel = { kind: "allSettled-single-fulfilled" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.allSettled.call(Ctor, [t0.thenable]);

	assert.sameValue(t0.onFulfilled("ok"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(resolveCalls[0].length, 1);
	assert.sameValue(resolveCalls[0][0].status, "fulfilled");
	assert.sameValue(resolveCalls[0][0].value, "ok");

	// Duplicate calls (both resolve and reject share alreadyCalled).
	assert.sameValue(t0.onFulfilled("ok-dup"), undefined);
	assert.sameValue(t0.onRejected("err-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettled: single-element rejected
{
	const sentinel = { kind: "allSettled-single-rejected" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.allSettled.call(Ctor, [t0.thenable]);

	assert.sameValue(t0.onRejected("boom"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(resolveCalls[0].length, 1);
	assert.sameValue(resolveCalls[0][0].status, "rejected");
	assert.sameValue(resolveCalls[0][0].reason, "boom");

	assert.sameValue(t0.onRejected("boom-dup"), undefined);
	assert.sameValue(t0.onFulfilled("ok-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettled: multi-element ending with fulfilled
{
	const sentinel = 12345;
	const { Ctor, resolveCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	Promise.allSettled.call(Ctor, [t0.thenable, t1.thenable]);

	assert.sameValue(t0.onRejected("r0"), undefined);
	assert.sameValue(t0.onFulfilled("v0-ignored"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t1.onFulfilled("v1"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(resolveCalls[0][0].status, "rejected");
	assert.sameValue(resolveCalls[0][0].reason, "r0");
	assert.sameValue(resolveCalls[0][1].status, "fulfilled");
	assert.sameValue(resolveCalls[0][1].value, "v1");

	assert.sameValue(t1.onFulfilled("v1-dup"), undefined);
	assert.sameValue(t1.onRejected("r1-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettled: multi-element ending with rejected
{
	const sentinel = "allSettled-multi-rejected";
	const { Ctor, resolveCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	Promise.allSettled.call(Ctor, [t0.thenable, t1.thenable]);

	assert.sameValue(t0.onFulfilled("v0"), undefined);
	assert.sameValue(t0.onRejected("r0-ignored"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t1.onRejected("r1"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(resolveCalls[0][0].status, "fulfilled");
	assert.sameValue(resolveCalls[0][0].value, "v0");
	assert.sameValue(resolveCalls[0][1].status, "rejected");
	assert.sameValue(resolveCalls[0][1].reason, "r1");

	assert.sameValue(t1.onRejected("r1-dup"), undefined);
	assert.sameValue(t1.onFulfilled("v1-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.any: single-element rejected
{
	const sentinel = { kind: "any-single" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise("unused", sentinel);
	const t0 = makeThenable();
	Promise.any.call(Ctor, [t0.thenable]);

	assert.sameValue(t0.onRejected("e0"), sentinel);
	assert.sameValue(resolveCalls.length, 0);
	assert.sameValue(rejectCalls.length, 1);
	assert.sameValue(rejectCalls[0] instanceof AggregateError, true);
	assert.sameValue(rejectCalls[0].errors.length, 1);
	assert.sameValue(rejectCalls[0].errors[0], "e0");

	assert.sameValue(t0.onRejected("e0-dup"), undefined);
	assert.sameValue(rejectCalls.length, 1);
}

// Promise.any: multi-element rejected out of order
{
	const sentinel = Symbol("any-multi");
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise("unused", sentinel);
	const t0 = makeThenable();
	const t1 = makeThenable();
	const t2 = makeThenable();
	Promise.any.call(Ctor, [t0.thenable, t1.thenable, t2.thenable]);

	assert.sameValue(t2.onRejected("e2"), undefined);
	assert.sameValue(t2.onRejected("e2-dup"), undefined);
	assert.sameValue(rejectCalls.length, 0);

	assert.sameValue(t0.onRejected("e0"), undefined);
	assert.sameValue(rejectCalls.length, 0);

	assert.sameValue(t1.onRejected("e1"), sentinel);
	assert.sameValue(resolveCalls.length, 0);
	assert.sameValue(rejectCalls.length, 1);
	assert.sameValue(rejectCalls[0] instanceof AggregateError, true);
	assert.sameValue(rejectCalls[0].errors.join(","), "e0,e1,e2");

	assert.sameValue(t1.onRejected("e1-dup"), undefined);
	assert.sameValue(t0.onRejected("e0-dup"), undefined);
	assert.sameValue(rejectCalls.length, 1);
}

// Promise.allKeyed: single-element
{
	const sentinel = { kind: "allKeyed-single" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.allKeyed.call(Ctor, { a: t0.thenable });

	assert.sameValue(t0.onFulfilled(7), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(Object.getPrototypeOf(resolveCalls[0]), null);
	assert.sameValue(resolveCalls[0].a, 7);

	assert.sameValue(t0.onFulfilled(8), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allKeyed: multi-element
{
	const sentinel = Symbol("allKeyed-multi");
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	const t2 = makeThenable();
	Promise.allKeyed.call(Ctor, { a: t0.thenable, b: t1.thenable, c: t2.thenable });

	assert.sameValue(t1.onFulfilled(2), undefined);
	assert.sameValue(t1.onFulfilled(20), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t0.onFulfilled(1), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t2.onFulfilled(3), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(Object.getPrototypeOf(resolveCalls[0]), null);
	assert.sameValue(resolveCalls[0].a, 1);
	assert.sameValue(resolveCalls[0].b, 2);
	assert.sameValue(resolveCalls[0].c, 3);

	assert.sameValue(t2.onFulfilled(30), undefined);
	assert.sameValue(t0.onFulfilled(10), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettledKeyed: single-element fulfilled
{
	const sentinel = { kind: "allSettledKeyed-single-fulfilled" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.allSettledKeyed.call(Ctor, { a: t0.thenable });

	assert.sameValue(t0.onFulfilled("v"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(Object.getPrototypeOf(resolveCalls[0]), null);
	assert.sameValue(resolveCalls[0].a.status, "fulfilled");
	assert.sameValue(resolveCalls[0].a.value, "v");

	assert.sameValue(t0.onFulfilled("v-dup"), undefined);
	assert.sameValue(t0.onRejected("r-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettledKeyed: single-element rejected
{
	const sentinel = { kind: "allSettledKeyed-single-rejected" };
	const { Ctor, resolveCalls, rejectCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	Promise.allSettledKeyed.call(Ctor, { a: t0.thenable });

	assert.sameValue(t0.onRejected("r"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(rejectCalls.length, 0);
	assert.sameValue(Object.getPrototypeOf(resolveCalls[0]), null);
	assert.sameValue(resolveCalls[0].a.status, "rejected");
	assert.sameValue(resolveCalls[0].a.reason, "r");

	assert.sameValue(t0.onRejected("r-dup"), undefined);
	assert.sameValue(t0.onFulfilled("v-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettledKeyed: multi-element ending with fulfilled
{
	const sentinel = 9876;
	const { Ctor, resolveCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	Promise.allSettledKeyed.call(Ctor, { first: t0.thenable, second: t1.thenable });

	assert.sameValue(t0.onRejected("err0"), undefined);
	assert.sameValue(t0.onFulfilled("val0-ignored"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t1.onFulfilled("val1"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(resolveCalls[0].first.status, "rejected");
	assert.sameValue(resolveCalls[0].first.reason, "err0");
	assert.sameValue(resolveCalls[0].second.status, "fulfilled");
	assert.sameValue(resolveCalls[0].second.value, "val1");

	assert.sameValue(t1.onFulfilled("val1-dup"), undefined);
	assert.sameValue(t1.onRejected("err1-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Promise.allSettledKeyed: multi-element ending with rejected
{
	const sentinel = "allSettledKeyed-multi-rejected";
	const { Ctor, resolveCalls } = makeCustomPromise(sentinel, "unused");
	const t0 = makeThenable();
	const t1 = makeThenable();
	Promise.allSettledKeyed.call(Ctor, { first: t0.thenable, second: t1.thenable });

	assert.sameValue(t0.onFulfilled("val0"), undefined);
	assert.sameValue(t0.onRejected("err0-ignored"), undefined);
	assert.sameValue(resolveCalls.length, 0);

	assert.sameValue(t1.onRejected("err1"), sentinel);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(resolveCalls[0].first.status, "fulfilled");
	assert.sameValue(resolveCalls[0].first.value, "val0");
	assert.sameValue(resolveCalls[0].second.status, "rejected");
	assert.sameValue(resolveCalls[0].second.reason, "err1");

	assert.sameValue(t1.onRejected("err1-dup"), undefined);
	assert.sameValue(t1.onFulfilled("val1-dup"), undefined);
	assert.sameValue(resolveCalls.length, 1);
}

// Synchronous settlement during iteration returns undefined because iteration itself
// still holds one remaining element count until exhaustion.
{
	const sentinel = { kind: "sync-during-iteration" };
	const { Ctor, resolveCalls } = makeCustomPromise(sentinel, "unused");
	let syncReturn = "not-called";
	const thenable = {
		then(onFulfilled) {
			syncReturn = onFulfilled("early");
		},
	};
	Promise.all.call(Ctor, [thenable]);
	assert.sameValue(syncReturn, undefined);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(resolveCalls[0][0], "early");
}

// Abrupt completion from capability [[Resolve]] / [[Reject]] propagates out of
// the final element settlement function, and duplicate calls still return undefined.
{
	const boom = new Error("resolver threw");
	const { Ctor, resolveCalls } = makeCustomPromise(boom, "unused", { throwOnResolve: true });
	const t0 = makeThenable();
	Promise.all.call(Ctor, [t0.thenable]);

	let caught;
	try {
		t0.onFulfilled(1);
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught, boom);
	assert.sameValue(resolveCalls.length, 1);
	assert.sameValue(t0.onFulfilled(2), undefined);
	assert.sameValue(resolveCalls.length, 1);
}
{
	const boom = new Error("rejecter threw");
	const { Ctor, rejectCalls } = makeCustomPromise("unused", boom, { throwOnReject: true });
	const t0 = makeThenable();
	Promise.any.call(Ctor, [t0.thenable]);

	let caught;
	try {
		t0.onRejected(1);
	} catch (e) {
		caught = e;
	}
	assert.sameValue(caught, boom);
	assert.sameValue(rejectCalls.length, 1);
	assert.sameValue(t0.onRejected(2), undefined);
	assert.sameValue(rejectCalls.length, 1);
}
