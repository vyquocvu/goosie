// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Searches for a case-insensitive ASCII literal or a pattern that starts with a character class find matches past the start of ASCII and non-ASCII subjects"
---*/

assert.sameValue(/hello/i.test("xxxHeLLoyyy"), true, "test of a case-insensitive literal");
assert.sameValue(/hello/i.exec("xxxHeLLoyyy").index, 3, "the index of a case-insensitive literal");
assert.sameValue("aAbB".replace(/ab/gi, "X"), "aXB", "a global replace of a case-insensitive literal");
assert.sameValue(/[xy]123/.exec("zzzz y123")[0], "y123", "a leading character class");
assert.sameValue(/[xy]123/.test("zzzz w123"), false, "a leading character class that does not match");
assert.sameValue("café HELLO".match(/hello/i)[0], "HELLO", "a case-insensitive literal in a non-ASCII subject");
