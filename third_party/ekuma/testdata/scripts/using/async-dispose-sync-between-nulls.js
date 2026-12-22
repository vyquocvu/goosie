// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "DisposeResources synthetic Await(undefined) before sync-dispose leaves hasAwaited false"
flags: [async]
---*/

var log = [];

async function withUsing() {
	await using a = null;
	using b = {
		[Symbol.dispose]() {
			log.push("sync-dispose");
		},
	};
	await using c = null;
	log.push("body-end");
}

async function withTwoSyncAfterNulls() {
	using d = {
		[Symbol.dispose]() {
			log.push("d");
		},
	};
	await using c = null;
	using b = {
		[Symbol.dispose]() {
			log.push("b");
		},
	};
	await using a = null;
	log.push("body");
}

function tickCounter(prefix) {
	return Promise.resolve().then(() => {
		log.push(prefix + ":1");
	}).then(() => {
		log.push(prefix + ":2");
	}).then(() => {
		log.push(prefix + ":3");
	});
}

var p1 = withUsing().then(() => {
	log.push("using-done");
});
var t1 = tickCounter("t1");

Promise.all([p1, t1]).then(() => {
	// c triggers a synthetic Await(undefined) before b without setting hasAwaited,
	// so a triggers the final Await(undefined).
	assert.sameValue(log.join(","), "body-end,sync-dispose,t1:1,t1:2,using-done,t1:3");

	log = [];
	var stack = new AsyncDisposableStack();
	stack.use(null);
	stack.use({
		[Symbol.dispose]() {
			log.push("stack-sync");
		},
	});
	stack.use(null);
	var p2 = stack.disposeAsync().then(() => {
		log.push("stack-done");
	});
	var t2 = tickCounter("t2");
	return Promise.all([p2, t2]);
}).then(() => {
	assert.sameValue(log.join(","), "stack-sync,t2:1,stack-done,t2:2,t2:3");

	log = [];
	var p3 = withTwoSyncAfterNulls().then(() => {
		log.push("done");
	});
	var t3 = Promise.resolve().then(() => {
		log.push("t1");
	}).then(() => {
		log.push("t2");
	}).then(() => {
		log.push("t3");
	});
	return Promise.all([p3, t3]);
}).then(() => {
	// a triggers a synthetic Await(undefined) before b without setting hasAwaited,
	// so c triggers a second synthetic Await(undefined) before d.
	assert.sameValue(log.join(","), "body,b,t1,d,t2,done,t3");
}).then(() => $DONE(), $DONE);
