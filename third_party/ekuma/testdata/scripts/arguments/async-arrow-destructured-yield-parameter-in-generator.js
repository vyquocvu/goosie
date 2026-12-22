// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An async arrow in a generator cannot bind yield in a destructured parameter"
negative:
  phase: parse
  type: SyntaxError
---*/

function* g() { return async ([yield]) => 1; }
