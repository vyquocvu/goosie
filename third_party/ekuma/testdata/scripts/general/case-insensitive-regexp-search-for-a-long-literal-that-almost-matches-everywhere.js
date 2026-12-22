// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A case-insensitive search for a long literal that matches all but its last character at every position finds no match"
---*/

const subject = "q".repeat(100000);
assert.sameValue(subject.match(new RegExp("q".repeat(50000) + "a", "i")), null);
