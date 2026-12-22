// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An object with more than 65535 properties reads, stores, and deletes them"
---*/

// Exceed the 16-bit packed slot length/capacity (65535) on a plain object.
const o = {};
for (let i = 0; i < 65540; i++) {
	o["p" + i] = i;
}
assert.sameValue(o.p0, 0, "the first property");
assert.sameValue(o.p65534, 65534, "property 65534");
assert.sameValue(o.p65535, 65535, "property 65535");
assert.sameValue(o.p65539, 65539, "the last property");
o.p65539 = -1;
delete o.p0;
assert.sameValue("p0" in o, false, "the deleted property");
assert.sameValue(o.p65539, -1, "the replaced property");
