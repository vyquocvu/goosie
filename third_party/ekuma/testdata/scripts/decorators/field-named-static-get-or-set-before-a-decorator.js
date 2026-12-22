// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A line break ends a field named static, get, or set before a decorator"
---*/

function dec(v) { return v; }
class C {
	static
	@dec
	a = 1
	get
	@dec
	b = 2
	set
	@dec
	c = 3
}
const inst = new C();
assert.sameValue(Object.hasOwn(inst, "static"), true);
assert.sameValue(Object.hasOwn(inst, "get"), true);
assert.sameValue(Object.hasOwn(inst, "set"), true);
assert.sameValue(inst.a, 1);
assert.sameValue(inst.b, 2);
assert.sameValue(inst.c, 3);
