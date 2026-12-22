// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "base64 and hex decoding around whole chunks"
flags: [noStrict]
---*/

function r(f) { try { return f(); } catch (e) { return e.name; } }
var a = new Uint8Array(4), b = new Uint8Array(8);
assert.sameValue(Uint8Array.fromBase64("AQID BAUG\nBw==").join(), "1,2,3,4,5,6,7");
assert.sameValue(Uint8Array.fromBase64("AQIDBA-_", {alphabet: "base64url"}).join(), "1,2,3,4,15,191");
var r1 = a.setFromBase64("AQIDBAUG");
assert.sameValue(r1.read, 4);
assert.sameValue(r1.written, 3);
assert.sameValue(a.join(), "1,2,3,0");
assert.sameValue(r(() => b.setFromBase64("AQIDBAUG*AAA")), "SyntaxError");
assert.sameValue(b.join(), "1,2,3,4,5,6,0,0");
assert.sameValue(Uint8Array.fromBase64("AQIDBA", {lastChunkHandling: "stop-before-partial"}).join(), "1,2,3");
assert.sameValue(Uint8Array.fromHex("00ff10Ab").join(), "0,255,16,171");
var r2 = a.setFromHex("0102030405");
assert.sameValue(r2.read, 8);
assert.sameValue(r2.written, 4);
assert.sameValue(r(() => a.setFromHex("0102zz")), "SyntaxError");
assert.sameValue(a.join(), "1,2,3,4");
