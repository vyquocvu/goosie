// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An async generator given 305 next calls before it runs answers the first 300 with its values in order and the rest with done"
flags: [async]
---*/

async function* gen() {
	for (let i = 0; i < 300; i++) {
		yield i;
	}
}
const g = gen();
const requests = [];
for (let i = 0; i < 305; i++) {
	requests.push(g.next());
}
Promise.all(requests).then((results) => {
	assert.sameValue(results.length, 305);
	for (let i = 0; i < 300; i++) {
		assert.sameValue(results[i].value, i);
		assert.sameValue(results[i].done, false);
	}
	for (let i = 300; i < 305; i++) {
		assert.sameValue(results[i].value, undefined);
		assert.sameValue(results[i].done, true);
	}
}).then(() => $DONE(), $DONE);
