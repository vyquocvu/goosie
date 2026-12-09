package goja

import "testing"

func TestAsyncGeneratorBasic(t *testing.T) {
	const SCRIPT = `
	let trace = "";
	async function* g() {
		trace += "a";
		const sent = yield Promise.resolve(42);
		trace += "b" + sent;
		const awaited = await Promise.resolve(7);
		yield awaited;
		return Promise.resolve(99);
	}
	let it = g();
	assert.sameValue(trace, "");
	let r = await it.next("first");
	assert.sameValue(trace, "a");
	assert.sameValue(r.value, 42);
	assert.sameValue(r.done, false);
	r = await it.next("second");
	assert.sameValue(r.value, 7);
	assert.sameValue(r.done, false);
	assert.sameValue(trace, "absecond");
	r = await it.next();
	assert.sameValue(r.value, 99);
	assert.sameValue(r.done, true);
	r = await it.next();
	assert.sameValue(r.done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorYieldRejectCaughtInside(t *testing.T) {
	const SCRIPT = `
	async function* g() {
		try {
			yield Promise.reject(new Error("yrej"));
		} catch (e) {
			assert.sameValue(e.message, "yrej");
			yield "after";
		}
	}
	let it = g();
	let r = await it.next();
	assert.sameValue(r.value, "after");
	assert.sameValue(r.done, false);
	r = await it.next();
	assert.sameValue(r.done, true);
	let caught = "";
	async function* g2() { return Promise.reject(new Error("rrej")); }
	try { await g2().next(); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "rrej");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorConcurrentNextFIFO(t *testing.T) {
	const SCRIPT = `
	async function* g() {
		yield await Promise.resolve(10);
		yield 20;
		yield 30;
	}
	let it = g();
	let order = [];
	let p1 = it.next().then(v => order.push(v.value));
	let p2 = it.next().then(v => order.push(v.value));
	let p3 = it.next().then(v => order.push(v.value));
	await Promise.all([p1, p2, p3]);
	assert.sameValue(order.join(","), "10,20,30");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorThrowAndReturn(t *testing.T) {
	const SCRIPT = `
	async function* g() {
		try { yield 1; } catch (e) { yield "caught:" + e.message; }
	}
	let it = g();
	assert.sameValue((await it.next()).value, 1);
	let r = await it.throw(new Error("injected"));
	assert.sameValue(r.value, "caught:injected");
	assert.sameValue(r.done, false);
	r = await it.next();
	assert.sameValue(r.done, true);

	async function* g2() { yield 1; yield 2; }
	let it2 = g2();
	await it2.next();
	r = await it2.return(Promise.resolve(77));
	assert.sameValue(r.value, 77);
	assert.sameValue(r.done, true);
	r = await it2.next();
	assert.sameValue(r.done, true);

	async function* g3() { yield 1; }
	let it3 = g3();
	r = await it3.return(123);
	assert.sameValue(r.value, 123);
	assert.sameValue(r.done, true);

	let caught = "";
	async function* g4() { yield 1; }
	try { await g4().throw(new Error("early")); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "early");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorReturnFinallyYields(t *testing.T) {
	const SCRIPT = `
	async function* g() {
		try { yield 1; } finally { yield 22; }
	}
	let it = g();
	assert.sameValue((await it.next()).value, 1);
	let r = await it.return(77);
	assert.sameValue(r.value, 22);
	assert.sameValue(r.done, false);
	r = await it.next();
	assert.sameValue(r.value, 77);
	assert.sameValue(r.done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorPrototypeChain(t *testing.T) {
	const SCRIPT = `
	async function* af() { yield 1; }
	const AFP = Object.getPrototypeOf(af);
	assert.sameValue(AFP[Symbol.toStringTag], "AsyncGeneratorFunction");
	assert.sameValue(Object.getPrototypeOf(AFP), Function.prototype);
	const AGP = AFP.prototype;
	assert.sameValue(AGP[Symbol.toStringTag], "AsyncGenerator");
	assert.sameValue(typeof AGP.next, "function");
	assert.sameValue(typeof AGP.return, "function");
	assert.sameValue(typeof AGP.throw, "function");
	const AIP = Object.getPrototypeOf(AGP);
	assert.sameValue(typeof AIP[Symbol.asyncIterator], "function");
	assert.sameValue(Object.getPrototypeOf(AIP), Object.prototype);
	let it = af();
	assert.sameValue(Object.getPrototypeOf(it), af.prototype);
	assert.sameValue(it[Symbol.asyncIterator](), it);
	assert.sameValue(it[Symbol.iterator], undefined);
	assert.sameValue(Object.prototype.toString.call(it), "[object AsyncGenerator]");
	assert.sameValue(Object.prototype.toString.call(af), "[object AsyncGeneratorFunction]");
	assert.throws(TypeError, () => new af());
	const Ctor = AFP.constructor;
	assert.sameValue(Ctor.name, "AsyncGeneratorFunction");
	const made = Ctor("x", "yield x;");
	assert.sameValue(Object.getPrototypeOf(made), AFP);
	assert.sameValue((await made(5).next()).value, 5);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorMethods(t *testing.T) {
	const SCRIPT = `
	const key = "dyn";
	const o = {
		async *m() { yield 1; yield 2; },
		async *[key]() { yield 3; }
	};
	let it = o.m();
	assert.sameValue((await it.next()).value, 1);
	assert.sameValue((await it.next()).value, 2);
	it = o[key]();
	assert.sameValue((await it.next()).value, 3);
	class C {
		constructor() { this.x = 41; }
		async *cm() { yield this.x + 1; }
		static async *sm() { yield 9; }
	}
	it = new C().cm();
	assert.sameValue((await it.next()).value, 42);
	it = C.sm();
	assert.sameValue((await it.next()).value, 9);
	const AFP = Object.getPrototypeOf(o.m);
	assert.sameValue(AFP[Symbol.toStringTag], "AsyncGeneratorFunction");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorDelegation(t *testing.T) {
	const SCRIPT = `
	async function* inner() { yield Promise.resolve(10); yield 20; return 30; }
	async function* outer() {
		const r = yield* inner();
		yield r;
	}
	let it = outer();
	assert.sameValue((await it.next()).value, 10);
	assert.sameValue((await it.next()).value, 20);
	assert.sameValue((await it.next()).value, 30);
	assert.sameValue((await it.next()).done, true);

	function* syncInner() {
		const v = yield 1;
		yield "got:" + v;
		return "sync-ret";
	}
	async function* outer2() {
		const r = yield* syncInner();
		yield "r:" + r;
	}
	it = outer2();
	assert.sameValue((await it.next()).value, 1);
	assert.sameValue((await it.next("hello")).value, "got:hello");
	assert.sameValue((await it.next()).value, "r:sync-ret");
	assert.sameValue((await it.next()).done, true);

	async function* outer3() {
		const r = yield* [Promise.resolve(1), 2];
		yield typeof r;
	}
	it = outer3();
	assert.sameValue((await it.next()).value, 1);
	assert.sameValue((await it.next()).value, 2);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorDelegationReturnThrow(t *testing.T) {
	const SCRIPT = `
	let order = [];
	async function* inner() {
		try { yield 1; yield 2; } finally { order.push("inner-finally"); }
	}
	async function* outer() {
		try { yield* inner(); } finally { order.push("outer-finally"); }
	}
	let it = outer();
	assert.sameValue((await it.next()).value, 1);
	let r = await it.return(9);
	assert.sameValue(r.value, 9);
	assert.sameValue(r.done, true);
	assert.sameValue(order.join(","), "inner-finally,outer-finally");

	async function* inner2() {
		try { yield 1; } catch (e) { yield "inner-caught:" + e.message; return 5; }
	}
	async function* outer2() {
		const v = yield* inner2();
		yield "v:" + v;
	}
	it = outer2();
	await it.next();
	r = await it.throw(new Error("fwd"));
	assert.sameValue(r.value, "inner-caught:fwd");
	r = await it.next();
	assert.sameValue(r.value, "v:5");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitSyncIterable(t *testing.T) {
	const SCRIPT = `
	let out = [];
	for await (const v of [Promise.resolve(1), 2, Promise.resolve(3)]) {
		out.push(v);
	}
	assert.sameValue(out.join(","), "1,2,3");
	let n = 0;
	for await (const v of "ab") { n++; }
	assert.sameValue(n, 2);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitAsyncIterable(t *testing.T) {
	const SCRIPT = `
	let calls = [];
	const iterable = {
		[Symbol.asyncIterator]() {
			let i = 0;
			return {
				async next() {
					calls.push("next");
					i++;
					if (i > 3) return { value: undefined, done: true };
					return { value: i, done: false };
				},
				async return(v) {
					calls.push("return");
					return { value: v, done: true };
				}
			};
		}
	};
	let out = [];
	for await (const v of iterable) {
		out.push(v);
		if (v === 2) break;
	}
	assert.sameValue(out.join(","), "1,2");
	assert.sameValue(calls.join(","), "next,next,return");
	for await (const v of (async function*() { yield 5; yield 6; })()) {
		out.push(v);
	}
	assert.sameValue(out.join(","), "1,2,5,6");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitCloseErrorSemantics(t *testing.T) {
	const SCRIPT = `
	function mk(returnImpl) {
		let i = 0;
		return {
			[Symbol.asyncIterator]() { return this; },
			async next() { return { value: ++i, done: false }; },
			return: returnImpl
		};
	}
	let caught = "";
	try {
		for await (const v of mk(async () => { throw new Error("retrej"); })) { break; }
	} catch (e) { caught = e.message; }
	assert.sameValue(caught, "retrej");

	caught = "";
	try {
		for await (const v of mk(async () => { throw new Error("retrej"); })) { throw new Error("body"); }
	} catch (e) { caught = e.message; }
	assert.sameValue(caught, "body");

	caught = "";
	async function retTest() {
		for await (const v of mk(async () => { throw new Error("retrej"); })) { return "ret"; }
	}
	try { await retTest(); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "retrej");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitNextRejectNoClose(t *testing.T) {
	const SCRIPT = `
	let returnCalled = false;
	const iterable = {
		[Symbol.asyncIterator]() {
			let i = 0;
			return {
				async next() {
					i++;
					if (i === 2) throw new Error("nextrej");
					return { value: i, done: false };
				},
				async return() { returnCalled = true; return { done: true }; }
			};
		}
	};
	let caught = "";
	try {
		for await (const v of iterable) { }
	} catch (e) { caught = e.message; }
	assert.sameValue(caught, "nextrej");
	assert.sameValue(returnCalled, false);

	caught = "";
	try {
		for await (const v of {}) { }
	} catch (e) { caught = e.constructor.name; }
	assert.sameValue(caught, "TypeError");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitInAsyncGenerator(t *testing.T) {
	const SCRIPT = `
	async function* outer() {
		for await (const v of [Promise.resolve(1), 2]) {
			yield v * 10;
		}
	}
	let out = [];
	for await (const v of outer()) { out.push(v); }
	assert.sameValue(out.join(","), "10,20");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorQueuedThrowWhileAwaiting(t *testing.T) {
	const SCRIPT = `
	let resolveD;
	const d = new Promise(res => { resolveD = res; });
	async function* g() {
		try {
			const v = await d;
			yield "yielded:" + v;
		} catch (e) {
			yield "caught:" + e.message;
		}
	}
	let it = g();
	let pn = it.next();
	let pt = it.throw(new Error("queued"));
	resolveD("ok");
	let r = await pn;
	assert.sameValue(r.value, "yielded:ok");
	r = await pt;
	assert.sameValue(r.value, "caught:queued");
	assert.sameValue((await it.next()).done, true);

	let rejectD;
	const d2 = new Promise((res, rej) => { rejectD = rej; });
	async function* g2() {
		try { await d2; yield 1; } catch (e) { yield "caught2:" + e.message; }
	}
	it = g2();
	pn = it.next();
	pt = it.throw(new Error("queued2"));
	rejectD(new Error("awaitrej"));
	r = await pn;
	assert.sameValue(r.value, "caught2:awaitrej");
	let caught = "";
	try { await pt; } catch (e) { caught = e.message; }
	assert.sameValue(caught, "queued2");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorQueuedReturnWhileAwaitRejects(t *testing.T) {
	const SCRIPT = `
	let rejectD;
	const d = new Promise((res, rej) => { rejectD = rej; });
	async function* g() {
		await d;
		yield 1;
	}
	let it = g();
	let pn = it.next();
	let pr = it.return(55);
	rejectD(new Error("awaitrej"));
	let caught = "";
	try { await pn; } catch (e) { caught = e.message; }
	assert.sameValue(caught, "awaitrej");
	let r = await pr;
	assert.sameValue(r.value, 55);
	assert.sameValue(r.done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorForcedReturnThroughForAwait(t *testing.T) {
	const SCRIPT = `
	let order = [];
	const iterable = {
		[Symbol.asyncIterator]() {
			let i = 0;
			return {
				async next() { return { value: ++i, done: false }; },
				async return(v) {
					order.push("iter-return-start");
					await Promise.resolve();
					order.push("iter-return-done");
					return { value: v, done: true };
				}
			};
		}
	};
	async function* outer() {
		for await (const v of iterable) {
			yield v;
		}
		yield "after-loop";
	}
	let it = outer();
	assert.sameValue((await it.next()).value, 1);
	let r = await it.return(99);
	assert.sameValue(r.value, 99);
	assert.sameValue(r.done, true);
	assert.sameValue(order.join(","), "iter-return-start,iter-return-done");
	assert.sameValue((await it.next()).done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorForcedThrowThroughForAwait(t *testing.T) {
	const SCRIPT = `
	let returnCalls = 0;
	const iterable = {
		[Symbol.asyncIterator]() {
			let i = 0;
			return {
				async next() { return { value: ++i, done: false }; },
				async return(v) { returnCalls++; return { value: v, done: true }; }
			};
		}
	};
	async function* outer() {
		for await (const v of iterable) {
			yield v;
		}
	}
	let it = outer();
	await it.next();
	let caught = "";
	try { await it.throw(new Error("forced")); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "forced");
	assert.sameValue(returnCalls, 1);
	assert.sameValue((await it.next()).done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitBreakInTryFinallyOrder(t *testing.T) {
	const SCRIPT = `
	let order = [];
	const iterable = {
		[Symbol.asyncIterator]() {
			return {
				async next() { order.push("next"); return { value: 1, done: false }; },
				async return(v) { order.push("return"); return { value: v, done: true }; }
			};
		}
	};
	for await (const v of iterable) {
		try { break; } finally { order.push("finally"); }
	}
	assert.sameValue(order.join(","), "next,finally,return");

	order = [];
	let caught = "";
	try {
		for await (const v of iterable) {
			try { break; } finally { order.push("finally"); throw new Error("finthrow"); }
		}
	} catch (e) { caught = e.message; }
	assert.sameValue(caught, "finthrow");
	assert.sameValue(order.join(","), "next,finally,return");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitNestedBreakOuterAndContinue(t *testing.T) {
	const SCRIPT = `
	let innerReturn = 0, outerReturn = 0;
	const inner = {
		[Symbol.asyncIterator]() { return this; },
		async next() { return { value: 1, done: false }; },
		async return(v) { innerReturn++; return { value: v, done: true }; }
	};
	const outer = {
		[Symbol.asyncIterator]() { return this; },
		async next() { return { value: 1, done: false }; },
		async return(v) { outerReturn++; return { value: v, done: true }; }
	};
	outerLoop: for await (const a of outer) {
		for await (const b of inner) { break outerLoop; }
	}
	assert.sameValue(innerReturn, 1);
	assert.sameValue(outerReturn, 1);

	let seen = [];
	const seq = {
		[Symbol.asyncIterator]() {
			let i = 0;
			return {
				async next() { i++; return { value: i, done: i > 2 }; },
				async return(v) { seen.push("return"); return { value: v, done: true }; }
			};
		}
	};
	for await (const v of seq) {
		if (v === 1) continue;
		seen.push(v);
	}
	assert.sameValue(seen.join(","), "2");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitOverAsyncGeneratorBreakRunsFinally(t *testing.T) {
	const SCRIPT = `
	let order = [];
	async function* gen() {
		try { yield 1; yield 2; } finally {
			order.push("finally-start");
			await Promise.resolve();
			order.push("finally-end");
		}
	}
	for await (const v of gen()) {
		order.push("got:" + v);
		break;
	}
	order.push("after");
	assert.sameValue(order.join(","), "got:1,finally-start,finally-end,after");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorReturnFinallyThrowsOuterFinally(t *testing.T) {
	const SCRIPT = `
	let order = [];
	async function* g() {
		try {
			try { yield 1; } finally { order.push("inner"); throw new Error("fin"); }
		} finally { order.push("outer"); }
	}
	let it = g();
	await it.next();
	let caught = "";
	try { await it.return(7); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "fin");
	assert.sameValue(order.join(","), "inner,outer");
	assert.sameValue((await it.next()).done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorSecondReturnReplacesValue(t *testing.T) {
	const SCRIPT = `
	let resumedWith = "unset";
	async function* g() {
		try { yield 1; } finally {
			const a = yield 22;
			resumedWith = String(a);
		}
	}
	let it = g();
	await it.next();
	let r = await it.return(1);
	assert.sameValue(r.value, 22);
	assert.sameValue(r.done, false);
	r = await it.return(2);
	assert.sameValue(r.value, 2);
	assert.sameValue(r.done, true);
	assert.sameValue(resumedWith, "undefined");
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorThrowWhileAwaitingReturn(t *testing.T) {
	const SCRIPT = `
	let after = false;
	async function* g() {
		try { yield 1; } finally { yield 22; after = true; }
	}
	let it = g();
	await it.next();
	let r = await it.return(1);
	assert.sameValue(r.value, 22);
	let caught = "";
	try { await it.throw(new Error("t")); } catch (e) { caught = e.message; }
	assert.sameValue(caught, "t");
	assert.sameValue(after, false);
	assert.sameValue((await it.next()).done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestAsyncGeneratorReturnStatementInsideForAwait(t *testing.T) {
	const SCRIPT = `
	let order = [];
	const inner = {
		[Symbol.asyncIterator]() { return this; },
		async next() { return { value: 1, done: false }; },
		async return(v) { order.push("closed"); return { value: v, done: true }; }
	};
	async function* g() {
		for await (const v of inner) {
			try { return "early"; } finally { order.push("finally"); }
		}
	}
	let it = g();
	let r = await it.next();
	assert.sameValue(r.value, "early");
	assert.sameValue(r.done, true);
	assert.sameValue(order.join(","), "finally,closed");

	async function* g2() {
		for await (const v of [1, 2, 3]) { yield v; break; }
		yield "after-break";
	}
	it = g2();
	assert.sameValue((await it.next()).value, 1);
	assert.sameValue((await it.next()).value, "after-break");
	assert.sameValue((await it.next()).done, true);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitValueGetterPhases(t *testing.T) {
	const SCRIPT = `
	let syncReturn = 0;
	const syncIter = {
		[Symbol.iterator]() {
			return {
				next() { return { get value() { throw new Error("valgetter"); }, done: false }; },
				return(v) { syncReturn++; return { value: v, done: true }; }
			};
		}
	};
	let caught = "";
	try { for await (const v of syncIter) { } } catch (e) { caught = e.message; }
	assert.sameValue(caught, "valgetter");
	assert.sameValue(syncReturn, 1);

	let asyncReturn = 0;
	const asyncIter = {
		[Symbol.asyncIterator]() {
			return {
				async next() { return { get value() { throw new Error("valgetter"); }, done: false }; },
				async return(v) { asyncReturn++; return { value: v, done: true }; }
			};
		}
	};
	caught = "";
	try { for await (const v of asyncIter) { } } catch (e) { caught = e.message; }
	assert.sameValue(caught, "valgetter");
	assert.sameValue(asyncReturn, 0);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestDelegationValueAwaitKinds(t *testing.T) {
	const SCRIPT = `
	async function* g1() {
		const r = yield* {
			[Symbol.iterator]() {
				let i = 0;
				return {
					next() {
						i++;
						if (i === 1) return { value: Promise.resolve(11), done: false };
						return { value: Promise.resolve(33), done: true };
					}
				};
			}
		};
		yield "r:" + r;
	}
	let it = g1();
	assert.sameValue((await it.next()).value, 11);
	assert.sameValue((await it.next()).value, "r:33");

	async function* g2() {
		const r = yield* {
			[Symbol.asyncIterator]() {
				let i = 0;
				return {
					async next() {
						i++;
						if (i === 1) return { value: Promise.resolve(11), done: false };
						return { value: Promise.resolve(33), done: true };
					}
				};
			}
		};
		yield r;
	}
	it = g2();
	let r1 = await it.next();
	assert.sameValue(r1.value instanceof Promise, true);
	assert.sameValue(await r1.value, 11);
	let r2 = await it.next();
	assert.sameValue(await r2.value, 33);
	return;
	`
	testAsyncFuncWithTestLibX(SCRIPT, _undefined, t)
}

func TestForAwaitSyntaxErrors(t *testing.T) {
	for _, src := range []string{
		"function f() { for await (const x of []) {} }",
		"function* f() { for await (const x of []) {} }",
		"for await (const x of []) {}",
	} {
		if _, err := Compile("", src, false); err == nil {
			t.Fatalf("expected SyntaxError for %q", src)
		}
	}
	if _, err := Compile("", "async function f() { for await (const x of []) {} }", false); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile("", "async function* f() { for await (const x of []) {} }", false); err != nil {
		t.Fatal(err)
	}
}
