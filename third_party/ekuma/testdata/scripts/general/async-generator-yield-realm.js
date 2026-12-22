// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "AsyncGeneratorYield creates its iterator result object in the generator's realm"
includes: [realm-assertions.js]
flags: [async]
---*/

const method = $262.createRealm();
const generator = $262.createRealm();
const check = realmAssertions({ caller: $262, method, generator });
const next = method.evalScript("(async function* () {})().next");
const makeImmediate = generator.evalScript("(async function* () { yield 1; })");
const makeAfterAwait = generator.evalScript("(async function* () { await 0; yield 2; })");

Promise.all([
	next.call(makeImmediate()),
	next.call(makeAfterAwait()),
]).then(([r1, r2]) => {
	assert.sameValue(r1.value, 1);
	assert.sameValue(r1.done, false);
	check.prototype(r1, "generator", "Object", "immediate yield result");

	assert.sameValue(r2.value, 2);
	assert.sameValue(r2.done, false);
	check.prototype(r2, "generator", "Object", "post-await yield result");
}).then($DONE, $DONE);
