// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "return of a generator disposes, and an error of disposing replaces the return"
flags: [noStrict]
---*/

var log = [];
function res(name, error) {
	return { [Symbol.dispose]() { log.push(name); if (error) throw error; } };
}
function* g(error) { using a = res("a", error); yield; }
var it = g();
it.next();
var r = it.return(1);
assert.sameValue(r.value, 1);
assert.sameValue(r.done, true);
log.push("returned");
it = g("boom");
it.next();
try { it.return(2); } catch (e) { log.push(e); }
log.push(it.next().done);
assert.sameValue(log.join(), "a,returned,a,boom,true");
