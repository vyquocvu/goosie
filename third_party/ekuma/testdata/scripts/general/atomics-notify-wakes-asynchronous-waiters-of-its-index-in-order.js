// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Atomics.notify wakes the asynchronous waiters of its index in order, as many as its count, and returns how many it woke"
flags: [async]
---*/

const log = [];
const ia = new Int32Array(new SharedArrayBuffer(16));
const woken = [];
for (let i = 0; i < 3; i++) {
	woken.push(Atomics.waitAsync(ia, 1, 0).value.then(r => log.push(i + r)));
}
Atomics.waitAsync(ia, 2, 0).value.then(r => log.push("other" + r));
assert.sameValue(Atomics.notify(ia, 1, 2), 2, "a count of two");
assert.sameValue(Atomics.notify(ia, 0), 0, "an index without waiters");
assert.sameValue(Atomics.notify(ia, 1), 1, "the last waiter");
assert.sameValue(Atomics.notify(ia, 1), 0, "no waiter left");
Promise.all(woken).then(() => {
	assert.sameValue(log.join(), "0ok,1ok,2ok", "the resolutions");
}).then($DONE, $DONE);
