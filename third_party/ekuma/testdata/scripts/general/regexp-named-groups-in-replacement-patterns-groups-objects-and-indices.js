// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Replacement patterns substitute named groups, including unmatched, missing and duplicate names, groups objects list every name without a prototype, and indices of named groups follow the match"
---*/

assert.sameValue("2026-01-02 2026-03-04".replace(/(?<y>\d{4})-(?<m>\d{2})-(?<d>\d{2})/g, "$<d>/$<m>/$<y>"), "02/01/2026 04/03/2026");
assert.sameValue("a1 b2".replace(/(?<k>[a-z])(?<v>\d)(?<opt>x)?/g, "$<k>=$<v>[$<opt>][$<missing>][$<>][$<toString>][$<__proto__>]"), "a=1[][][][][] b=2[][][][][]");
assert.sameValue("abc".replace(/(?<a>a)/, "$<a"), "$<abc");
assert.sameValue("abc".replace(/(a)/, "$<a>"), "$<a>bc");
assert.sameValue("foo bar baz".replace(/(?:(?<x>foo)|(?<x>bar))/g, "[$<x>]"), "[foo] [bar] baz");
assert.sameValue("a".replace(/(?:(?<x>b)|(?<x>c))?/, "[$<x>]"), "[]a");
assert.sameValue("😀x".replace(/(?<日本語>😀.)/u, "($<日本語>-$1-$$-$&)"), "(😀x-😀x-$-😀x)");

{
	const m = /(?<a>x)(?<b>y)?/d.exec("x");
	assert.sameValue(Object.keys(m.groups).join(), "a,b");
	assert.sameValue(m.groups.a, "x");
	assert.sameValue(m.groups.b, undefined);
	assert.sameValue(m.indices.groups.a[0], 0);
	assert.sameValue(m.indices.groups.a[1], 1);
	assert.sameValue(m.indices.groups.b, undefined);
	assert.sameValue(Object.getPrototypeOf(m.groups), null);
}

{
	const m = /(?:(?<x>a)|(?<x>b))(?<y>c)/d.exec("bc");
	assert.sameValue(Object.keys(m.groups).join(), "x,y");
	assert.sameValue(m.groups.x, "b");
	assert.sameValue(m.groups.y, "c");
	assert.sameValue(m.indices.groups.x[0], 0);
	assert.sameValue(m.indices.groups.x[1], 1);
}

// A groups object from a custom exec is read through its getter.
const r = {
	[Symbol.replace]: RegExp.prototype[Symbol.replace],
	exec() {
		return Object.assign(["a"], {
			index: 0,
			groups: {
				get k() {
					return "G";
				},
			},
		});
	},
};
assert.sameValue("a".replace(r, "$<k>"), "G");
