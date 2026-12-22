// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "In-place append and prepend across surrogate-pair seams preserve values, lengths, and snapshots"
---*/

// 1. Append one code unit at a time across surrogate pairs and lone surrogates.
{
	const src = ("hello \u{1F600} \uD800x\uDC00 \u{1D11E} ").repeat(40);
	let out = "";
	for (let i = 0; i < src.length; i++) {
		out += src[i];
	}
	assert.sameValue(out, src, "unit-by-unit append equals original");
	assert.sameValue(out.length, src.length, "append length matches");
	assert.sameValue(out.codePointAt(6), 0x1F600, "first emoji code point");
	assert.sameValue(out.codePointAt(9), 0xD800, "lone high surrogate preserved");
	assert.sameValue(out.codePointAt(11), 0xDC00, "lone low surrogate preserved");
	assert.sameValue(out.codePointAt(13), 0x1D11E, "second astral code point");
}

// 2. Prepend one code unit at a time (reversed builder) across surrogate pairs.
{
	const src = ("world \u{1F680} \uD83D! \u{1F600} ").repeat(40);
	let out = "";
	for (let i = src.length - 1; i >= 0; i--) {
		out = src[i] + out;
	}
	assert.sameValue(out, src, "unit-by-unit prepend equals original");
	assert.sameValue(out.length, src.length, "prepend length matches");
	assert.sameValue(out.codePointAt(6), 0x1F680, "prepended astral code point");
}

// 3. Snapshot taken at a trailing high surrogate must not be mutated by the next append.
{
	let out = "";
	for (let i = 0; i < 20; i++) {
		out += "abcd";
	}
	out += "\uD83D";
	const snap = out;
	out += "\uDE00tail";
	assert.sameValue(snap.length, 81, "snapshot length unchanged");
	assert.sameValue(snap.charCodeAt(80), 0xD83D, "snapshot trailing high surrogate unchanged");
	assert.sameValue(out.length, 86, "appended length");
	assert.sameValue(out.codePointAt(80), 0x1F600, "appended string joined pair");
	assert.sameValue(out.slice(82), "tail", "appended suffix");
}

// 4. Snapshot taken at a leading low surrogate must not be mutated by the next prepend.
{
	let out = "";
	for (let i = 0; i < 20; i++) {
		out = "abcd" + out;
	}
	out = "\uDE00" + out;
	const snap = out;
	out = "head\uD83D" + out;
	assert.sameValue(snap.length, 81, "prepend snapshot length unchanged");
	assert.sameValue(snap.charCodeAt(0), 0xDE00, "prepend snapshot leading low surrogate unchanged");
	assert.sameValue(out.length, 86, "prepended length");
	assert.sameValue(out.codePointAt(4), 0x1F600, "prepended string joined pair");
}

// 5. Self-concatenation across a surrogate seam does not alias or corrupt itself.
(function() {
	let s = "";
	for (let i = 0; i < 20; i++) {
		s += "\uDC00x\uD800";
	}
	const before = s;
	s += s;
	assert.sameValue(s.length, before.length * 2, "self-concat length");
	assert.sameValue(s.charCodeAt(0), 0xDC00, "self-concat leading low surrogate");
	assert.sameValue(s.codePointAt(before.length - 1), 0x10000, "self-concat seam joined pair");
	assert.sameValue(s.charCodeAt(s.length - 1), 0xD800, "self-concat trailing high surrogate");
})();

// 6. Owned joining prepend loop reaches in-place reversed surrogate pair join.
(function() {
	let s = "";
	for (let i = 0; i < 20; i++) {
		s = "\uDC00x\uD800" + s;
	}
	assert.sameValue(s.length, 60, "owned prepend length");
	assert.sameValue(s.charCodeAt(0), 0xDC00, "owned prepend leading low surrogate");
	assert.sameValue(s.charCodeAt(1), 0x78, "owned prepend ascii");
	assert.sameValue(s.codePointAt(2), 0x10000, "owned prepend joined pair");
	assert.sameValue(s.charCodeAt(59), 0xD800, "owned prepend trailing high surrogate");
})();
