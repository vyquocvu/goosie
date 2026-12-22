// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "replace with a global RegExp and replaceAll with a string substitute plain replacements and replacements with $ patterns"
---*/

assert.sameValue("a1b2c3".replace(/\d/g, "X"), "aXbXcX");
assert.sameValue("a1b2c3".replace(/(\d)/g, "[$1]"), "a[1]b[2]c[3]");
assert.sameValue("foo-foo-foo".replaceAll("foo", "bar"), "bar-bar-bar");
assert.sameValue("foo-foo-foo".replaceAll("foo", "$$$&"), "$foo-$foo-$foo");
