// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Await assimilates a foreign promise before the generator realm has used Promise"
flags: [async]
---*/

const other = $262.createRealm();
const make = other.evalScript("(async function* (p) { yield await p; })");
const next = (async function* () {})().next;
const p = Promise.resolve(1);
Promise.prototype.constructor = undefined;
p.then = resolve => resolve(42);
next.call(make(p)).then(r => {
	assert.sameValue(r.value, 42);
}).then($DONE, $DONE);
