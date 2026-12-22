// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Direct eval in a decorator expression sees the enclosing scope"
---*/

function withLocal() {
	let x = 10;
	@eval("x += 5, () => {}")
	class C {}
	return x;
}
const rSuper = ({
	m() {
		var r;
		class C {
			@eval("r = super.x, () => {}")
			n() {}
		}
		return r;
	},
	__proto__: { x: 99 }
}).m();
function WithCtor() {
	let seen;
	@eval("seen = (this instanceof WithCtor) + ':' + (new.target === WithCtor), () => {}")
	class C {}
	this.seen = seen;
}
assert.sameValue(withLocal(), 15);
assert.sameValue(rSuper, 99);
assert.sameValue(new WithCtor().seen, "true:true");
