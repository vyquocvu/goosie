// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An async arrow in an async generator cannot name a parameter yield"
negative:
  phase: parse
  type: SyntaxError
---*/

async function* g() { return async yield => 1; }
