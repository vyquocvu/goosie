// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Awaiting a return at the frame limit rejects only that request"
flags: [async]
---*/

async function* values() {
	yield 1;
	yield 2;
}

const it = values();
function fillStack() {
	try {
		return fillStack();
	} catch (e) {
		const request = it.return({get then() { return undefined; }});
		return request;
	}
}

it.next().then(fillStack).then(
	() => { throw new Error("expected stack overflow"); },
	error => {
		assert.sameValue(error instanceof RangeError, true);
		return it.next();
	}
).then(result => {
	assert.sameValue(result.value, 2);
}).then(() => $DONE(), $DONE);
