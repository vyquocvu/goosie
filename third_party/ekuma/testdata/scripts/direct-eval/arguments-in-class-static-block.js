// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Direct eval('arguments') in a class static initialization block throws SyntaxError"
---*/

function errName(fn) {
	try {
		fn();
		return "ok";
	} catch (e) {
		return e.name;
	}
}

assert.sameValue(errName(() => {
	class C {
		static { eval("arguments"); }
	}
}), "SyntaxError");

assert.sameValue(errName(() => {
	class D {
		static { (() => eval("arguments"))(); }
	}
}), "SyntaxError");

assert.sameValue(errName(() => {
	class E {
		static { eval("eval('arguments')"); }
	}
}), "SyntaxError");

// A regular function inside a static block has its own arguments object.
let len = -1;
class F {
	static {
		len = (function () { return eval("arguments").length; })(1, 2, 3);
	}
}
assert.sameValue(len, 3);
