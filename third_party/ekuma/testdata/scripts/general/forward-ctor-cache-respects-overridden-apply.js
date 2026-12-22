// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "forwarding constructor cache is not poisoned by a method with an own apply property"
---*/

function C() {
	this.init.apply(this, arguments);
}

const origApply = Function.prototype.apply;
try {
	function init1(x) {
		this.x = x;
	}
	function init2(x) {
		this.x = x * 2;
	}
	init2.apply = origApply;

	C.prototype = { init: init1 };
	assert.sameValue(new C(3).x, 3);

	C.prototype = { init: init2 };
	assert.sameValue(new C(3).x, 6);

	let calls = 0;
	Function.prototype.apply = function (thisArg, args) {
		calls++;
		return origApply.call(this, thisArg, args);
	};

	C.prototype = { init: init1 };
	const o = new C(7);
	assert.sameValue(o.x, 7);
	assert.sameValue(calls, 1);
} finally {
	Function.prototype.apply = origApply;
}
