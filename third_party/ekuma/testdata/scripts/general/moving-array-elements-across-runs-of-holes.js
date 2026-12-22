// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Array methods move elements across runs of holes as they do on ordinary objects"
---*/

class Sub extends Array {}
// Alternating runs of elements and holes of the given lengths.
function fill(o, runs) {
	var n = 0;
	runs.forEach((len, j) => {
		for (var i = 0; i < len; i++, n++) {
			if (j % 2 === 0) o[n] = n;
		}
	});
	o.length = n;
	return o;
}
var calls = {
	shift: o => Array.prototype.shift.call(o),
	unshift: o => Array.prototype.unshift.call(o, ...new Array(150).fill("u")),
	remove: o => Array.prototype.splice.call(o, 3, 150),
	insert: o => Array.prototype.splice.call(o, 3, 10, ...new Array(140).fill("s")),
	copyForward: o => Array.prototype.copyWithin.call(o, 100, 3),
	copyBackward: o => Array.prototype.copyWithin.call(o, 3, 100),
};
function show(o, keys) {
	const entries = keys.map(k => k + "=" + o[k]);
	return o.length + ":" + entries.join();
}

const layouts = [
	[5, 255, 1],
	[5, 256, 1],
	[5, 257, 1],
	[1, 127, 2, 130, 1],
	[1, 200, 1, 64, 1, 64, 100],
	[200, 500, 3],
	[3, 300, 200, 300],
	[1, 1, 1, 900, 1],
];
const failures = [];
for (const runs of layouts) {
	for (const name in calls) {
		const array = fill(new Sub(), runs);
		const object = fill({}, runs);
		calls[name](array);
		calls[name](object);
		const got = show(array, Object.keys(array));
		const want = show(object, Object.keys(object).filter(k => k !== "length"));
		if (got !== want) failures.push(name + " " + runs);
	}
}
assert.sameValue(failures.join("; "), "");
