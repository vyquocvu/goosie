// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp legacy static properties ($&, $1-$9, $+, $`, $') work for 0, 1-9, and >9 capturing groups"
---*/

// 0 capturing groups.
assert.sameValue(/foo/.test("xxfooyy"), true);
assert.sameValue(RegExp.lastMatch, "foo");
assert.sameValue(RegExp["$&"], "foo");
assert.sameValue(RegExp.leftContext, "xx");
assert.sameValue(RegExp["$`"], "xx");
assert.sameValue(RegExp.rightContext, "yy");
assert.sameValue(RegExp["$'"], "yy");
assert.sameValue(RegExp.lastParen, "");
assert.sameValue(RegExp["$+"], "");
for (let i = 1; i <= 9; i++) {
	assert.sameValue(RegExp["$" + i], "");
}

// 1-9 capturing groups, including an unmatched group.
assert.sameValue(/(a)(b)(c)?(d)/.test("12abd34"), true);
assert.sameValue(RegExp.lastMatch, "abd");
assert.sameValue(RegExp.leftContext, "12");
assert.sameValue(RegExp.rightContext, "34");
assert.sameValue(RegExp.$1, "a");
assert.sameValue(RegExp.$2, "b");
assert.sameValue(RegExp.$3, "");
assert.sameValue(RegExp.$4, "d");
assert.sameValue(RegExp.$5, "");
assert.sameValue(RegExp.lastParen, "d");
assert.sameValue(RegExp["$+"], "d");

// >9 capturing groups (15 groups) where group 15 matches.
const re15 = /(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)(k)(l)(m)(n)(o)?/;
assert.sameValue(re15.test("<abcdefghijklmno>"), true);
assert.sameValue(RegExp.lastMatch, "abcdefghijklmno");
assert.sameValue(RegExp.leftContext, "<");
assert.sameValue(RegExp.rightContext, ">");
assert.sameValue(RegExp.$1, "a");
assert.sameValue(RegExp.$2, "b");
assert.sameValue(RegExp.$3, "c");
assert.sameValue(RegExp.$4, "d");
assert.sameValue(RegExp.$5, "e");
assert.sameValue(RegExp.$6, "f");
assert.sameValue(RegExp.$7, "g");
assert.sameValue(RegExp.$8, "h");
assert.sameValue(RegExp.$9, "i");
assert.sameValue(RegExp.lastParen, "o");
assert.sameValue(RegExp["$+"], "o");

// >9 capturing groups (15 groups) where group 15 does not participate.
assert.sameValue(re15.test("[abcdefghijklmn]"), true);
assert.sameValue(RegExp.lastMatch, "abcdefghijklmn");
assert.sameValue(RegExp.leftContext, "[");
assert.sameValue(RegExp.rightContext, "]");
assert.sameValue(RegExp.$1, "a");
assert.sameValue(RegExp.$9, "i");
assert.sameValue(RegExp.lastParen, "");
assert.sameValue(RegExp["$+"], "");

// Many capturing groups (1000 groups) still report $1..$9 and $+ (group 1000) accurately.
const manyPattern = "(a)".repeat(999) + "(z)";
const manyRe = new RegExp(manyPattern);
const manyInput = "P" + "a".repeat(999) + "zQ";
assert.sameValue(manyRe.test(manyInput), true);
assert.sameValue(RegExp.leftContext, "P");
assert.sameValue(RegExp.rightContext, "Q");
assert.sameValue(RegExp.$1, "a");
assert.sameValue(RegExp.$9, "a");
assert.sameValue(RegExp.lastParen, "z");
assert.sameValue(RegExp["$+"], "z");
