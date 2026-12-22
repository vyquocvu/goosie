// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp captures survive adding an element and a named property"
---*/

const re = /(\w+)-(\d+)?-(\w+)/;
const m = re.exec("xx foo--bar yy");
m.push("extra");
m.extraProp = 7;

assert.sameValue(m[0], "foo--bar");
assert.sameValue(m[1], "foo");
assert.sameValue(m[2], undefined);
assert.sameValue(m[3], "bar");
assert.sameValue(m[4], "extra");
assert.sameValue(m.index, 3);
assert.sameValue(m.input, "xx foo--bar yy");
assert.sameValue(m.extraProp, 7);
