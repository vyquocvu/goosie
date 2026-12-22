// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A decorator cannot follow static on the same line"
negative:
  phase: parse
  type: SyntaxError
---*/

class C { static @dec x = 1 }
