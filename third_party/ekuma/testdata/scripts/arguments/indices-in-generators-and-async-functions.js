// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Generators and async functions read the forwarded arguments by index"
flags: [async]
---*/

function* g0() { return [arguments[0], arguments[1], arguments[2]].join(":"); }
function* g1(a) { return [a, arguments[0], arguments[1], arguments[2]].join(":"); }
async function a0() { return [arguments[0], arguments[1]].join(":"); }
async function a1(a) { return [a, arguments[0], arguments[1]].join(":"); }
async function* ag0() { yield arguments[0]; yield arguments[1]; }

let out = [];
out.push(g0(10, 20).next().value);
out.push(g1(1, 2, 3).next().value);
a0(30, 40).then(v => out.push(v));
a1(5, 6).then(v => out.push(v));
(async () => {
	const it = ag0(70, 80);
	out.push((await it.next()).value + ":" + (await it.next()).value);
	assert.sameValue(out.join("|"), "10:20:|1:1:2:3|30:40|5:5:6|70:80");
})().then(() => $DONE(), $DONE);
