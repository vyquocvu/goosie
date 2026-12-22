// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Appending and prepending short and empty strings preserve the text and length"
---*/

function build() {
	let a = "";
	let b = "";
	let c = "";
	let d = "";
	let aliased = "";
	const seen = [];
	for (let i = 0; i < 40; i++) {
		a += "ab";
		a += "";
		b = "xy" + b;
		b = "" + b;
		c += "0123456789ab";
		d = "abcdefghijkl" + d;
		aliased += "z";
		seen.push(aliased.length);
	}
	return [
		a.length, a.slice(0, 4), a.slice(-4),
		b.length, b.slice(0, 4), b.slice(-4),
		c.length, c.slice(0, 12), c.slice(-12),
		d.length, d.slice(0, 12), d.slice(-12),
		aliased.length, seen[39],
	].join(",");
}
assert.sameValue(build(), "80,abab,abab,80,xyxy,xyxy,480,0123456789ab,0123456789ab,480,abcdefghijkl,abcdefghijkl,40,40");
