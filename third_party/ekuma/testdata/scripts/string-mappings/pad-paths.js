// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "String.prototype.padStart and padEnd cover short, ASCII <=256, ASCII >256, single-copy, non-ASCII, and surrogate boundary paths"
---*/

// Short result path (<= 8 bytes)
assert.sameValue("a".padStart(4, "0"), "000a");
assert.sameValue("a".padEnd(4, "0"), "a000");

// Single-copy fill path (need == fill.length)
assert.sameValue("x".repeat(40).padEnd(41), "x".repeat(40) + " ");
assert.sameValue("x".repeat(40).padStart(41), " " + "x".repeat(40));
assert.sameValue("x".repeat(40).padEnd(43, "abc"), "x".repeat(40) + "abc");

// ASCII <= 256 bytes
assert.sameValue("1234567".padStart(12, "0"), "000001234567");
assert.sameValue("abc".padEnd(12, "."), "abc.........");
assert.sameValue("ab".padStart(256, "12345"), "12345".repeat(50) + "1234" + "ab");
assert.sameValue("ab".padEnd(256, "12345"), "ab" + "12345".repeat(50) + "1234");

// ASCII > 256 bytes (both fill < 4096 and fill >= 4096)
assert.sameValue("ab".padStart(257, "0"), "0".repeat(255) + "ab");
assert.sameValue("ab".padEnd(257, "0"), "ab" + "0".repeat(255));
assert.sameValue("1234567".padStart(1024, "0"), "0".repeat(1017) + "1234567");
const longFill = "abcdefg".repeat(600); // 4200 bytes
assert.sameValue("Z".padStart(5001, longFill), longFill + longFill.slice(0, 800) + "Z");
assert.sameValue("Z".padEnd(5001, longFill), "Z" + longFill + longFill.slice(0, 800));

// Non-ASCII subject or fill
assert.sameValue("é".padStart(10, "ab"), "ababababaé");
assert.sameValue("é".padEnd(10, "ab"), "éababababa");
assert.sameValue("x".padStart(6, "é"), "éééééx");
assert.sameValue("x".padEnd(6, "é"), "xééééé");

// Lead surrogate at end of subject meeting trail surrogate at start of fill (padEnd)
const joinedEnd = "a\uD83D".padEnd(4, "\uDE00b");
assert.sameValue(joinedEnd.length, 4);
assert.sameValue(joinedEnd.codePointAt(1), 0x1F600);
assert.sameValue(joinedEnd, "a\u{1F600}b");

// Trail surrogate at start of subject meeting lead surrogate at end of fill (padStart)
const joinedStart = "\uDE00z".padStart(4, "a\uD83D");
assert.sameValue(joinedStart.length, 4);
assert.sameValue(joinedStart.codePointAt(1), 0x1F600);
assert.sameValue(joinedStart, "a\u{1F600}z");

// Fill cut inside a surrogate pair
const cutStart = "x".padStart(4, "\u{1F600}"); // 3 code units of fill: U+D83D U+DE00 U+D83D + "x"
assert.sameValue(cutStart.length, 4);
assert.sameValue(cutStart.charCodeAt(0), 0xD83D);
assert.sameValue(cutStart.charCodeAt(1), 0xDE00);
assert.sameValue(cutStart.charCodeAt(2), 0xD83D);
assert.sameValue(cutStart.charCodeAt(3), 0x78);

const cutEnd = "x".padEnd(4, "\u{1F600}");
assert.sameValue(cutEnd.length, 4);
assert.sameValue(cutEnd.charCodeAt(0), 0x78);
assert.sameValue(cutEnd.charCodeAt(1), 0xD83D);
assert.sameValue(cutEnd.charCodeAt(2), 0xDE00);
assert.sameValue(cutEnd.charCodeAt(3), 0xD83D);
