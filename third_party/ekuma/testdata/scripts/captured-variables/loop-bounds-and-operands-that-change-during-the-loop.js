// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A loop reads a captured bound or operand again after a store, a getter, a call, valueOf, destructuring or Symbol.hasInstance changes it, and reads a let before its initialization only when the loop body runs"
---*/

(function () {
	var n = 5;
	var sum = 0;
	for (var i = 0; i < n; i++) {
		sum += i;
		if (i === 2) {
			n = 3;
		}
	}
	assert.sameValue(sum, 3);
})();

(function () {
	var n = 5;
	var setter = function () {
		n = 2;
	};
	var obj = {
		get x() {
			setter();
			return 10;
		},
	};
	var sum = 0;
	for (var i = 0; i < n; i++) {
		sum += obj.x;
	}
	assert.sameValue(sum, 20);
})();

(function () {
	var n = 5;
	function bump() {
		n = 2;
	}
	var sum = 0;
	for (var i = 0; i < n; i++) {
		sum += 1;
		bump();
	}
	assert.sameValue(sum, 2);
})();

(function () {
	const factor = 3;
	const arr = [1, 2, 3, 4];
	function id(x) {
		return x;
	}
	let sum = 0;
	for (let i = 0; i < arr.length; i++) {
		sum += id(arr[i]) * factor;
	}
	assert.sameValue(sum, 30);
})();

(function () {
	function run(m) {
		let s = 0;
		for (let i = 0; i < m; i++) {
			s += tdzVal;
		}
		return s;
	}
	assert.sameValue(run(0), 0);
	let error;
	try {
		run(1);
	} catch (e) {
		error = e;
	}
	assert.sameValue(error.constructor, ReferenceError);
	let tdzVal = 7;
	assert.sameValue(run(2), 14);
})();

(function () {
	const limit = 5;
	let count = 0;
	let caught = false;
	try {
		for (let i = 0; i < limit; i++) {
			count++;
			if (i === 2) {
				throw new Error("stop");
			}
		}
	} catch (e) {
		caught = true;
	}
	assert.sameValue(caught, true);
	assert.sameValue(count, 3);
})();

(function () {
	const x = 4;
	let sum = 0;
	for (let i = 0; i < x; i++) {
		{
			let x = 10;
			sum += x;
		}
		sum += x;
	}
	assert.sameValue(sum, 56);
})();

(function () {
	var limit = 4;
	var obj = {
		get v() {
			return 1;
		},
	};
	var s1 = 0;
	for (var i = 0; i < limit; i++) {
		s1 += obj.v;
	}
	var s2 = 0;
	for (var j = 0; j <= limit; j++) {
		s2 += obj.v;
	}
	assert.sameValue(s1, 4);
	assert.sameValue(i, 4);
	assert.sameValue(s2, 5);
	assert.sameValue(j, 5);
})();

(function () {
	var n = 5;
	var box = {
		valueOf() {
			n = 2;
			return 10;
		},
	};
	function inner() {
		var sum = 0;
		for (var i = 0; i < n; i++) {
			sum += box;
		}
		return sum;
	}
	assert.sameValue(inner(), 20);
})();

(function () {
	var n = 5;
	var obj = {
		get a() {
			n = 2;
			return 3;
		},
	};
	function inner() {
		var sum = 0;
		for (var i = 0; i < n; i++) {
			let {a} = obj;
			sum += a;
		}
		return sum;
	}
	assert.sameValue(inner(), 6);
})();

(function () {
	var n = 5;
	var C = {
		[Symbol.hasInstance]() {
			n = 2;
			return true;
		},
	};
	var x = {};
	function inner() {
		var count = 0;
		for (var i = 0; i < n; i++) {
			if (x instanceof C) {
				count++;
			}
		}
		return count;
	}
	assert.sameValue(inner(), 2);
})();
