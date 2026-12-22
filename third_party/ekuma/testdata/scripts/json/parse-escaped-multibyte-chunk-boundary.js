// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "JSON.parse handles escaped strings whose multi-byte UTF-8 code point straddles a 64 KiB chunk boundary"
---*/

const prefix = "a".repeat(65535);
const text = JSON.parse('"' + prefix + "\u3042\\n" + prefix + "\u{1F600}\\t\"");
assert.sameValue(text, prefix + "\u3042\n" + prefix + "\u{1F600}\t");
