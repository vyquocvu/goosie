// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "string replacement at surrogate boundaries"
flags: [noStrict]
---*/

assert.sameValue("😀".replace("\ud83d", "_"), "_\ude00");
assert.sameValue("😀😀".replaceAll("\ude00", "_"), "\ud83d_\ud83d_");
assert.sameValue("😀".replaceAll("", "_"), "_\ud83d_\ude00_");
assert.sameValue("😀".replace("\ude00", "[$&][$\u0060][$']"), "\ud83d[\ude00][\ud83d][]");
