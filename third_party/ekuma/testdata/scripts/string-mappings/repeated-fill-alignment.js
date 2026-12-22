// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Repeated fills keep pattern alignment and valid WTF-8 past 128 KB when fill byte length does not divide 65536"
---*/

function firstBad(s, fill, off) {
	for (let i = off; i < s.length; i++) {
		if (s[i] !== fill[(i - off) % fill.length]) {
			return i;
		}
	}
	return -1;
}

assert.sameValue(firstBad(new Array(100001).join("abc"), "abc", 0), -1);
assert.sameValue(firstBad(new Array(60001).join("abcde"), "abcde", 0), -1);
assert.sameValue(firstBad("é".padEnd(300000, "abc"), "abc", 1), -1);
assert.sameValue("".padEnd(70000, "\ud800").length, 70000);
assert.sameValue([..."".padEnd(65535, "\ud800")].length, 65535);
