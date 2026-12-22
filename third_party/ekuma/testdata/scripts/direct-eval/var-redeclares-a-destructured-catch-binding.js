// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Sloppy eval cannot redeclare a destructured catch binding"
flags: [noStrict]
negative:
  phase: runtime
  type: SyntaxError
---*/

try {
	throw { e: 1 };
} catch ({ e }) {
	eval("var e = 2");
}
