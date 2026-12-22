// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Calls without a receiver from a function pass undefined as this to a strict function and the global object to a sloppy one"
flags: [noStrict]
---*/

function strictThis() { "use strict"; return this; }
function sloppyThis() { return this; }
function check() { return strictThis() === undefined && sloppyThis() === globalThis; }
check();
assert.sameValue(check(), true, "the second call");
