// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A call to an independent reject function cannot discard Promise.all results"
flags: [async]
---*/

const first = Promise.withResolvers();
const second = Promise.withResolvers();
second.promise.catch(() => {});
function C(executor) {
	executor(first.resolve, second.reject);
	return first.promise;
}
C.resolve = x => x;
Promise.all.call(C, [{
	then(resolve, reject) {
		reject("other");
		resolve(42);
	},
}]).then(values => assert.sameValue(values[0], 42)).then($DONE, $DONE);
