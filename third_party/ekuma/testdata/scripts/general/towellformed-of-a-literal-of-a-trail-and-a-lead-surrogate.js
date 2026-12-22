// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "toWellFormed of a string literal of a lone trail surrogate followed by a lone lead surrogate replaces each with U+FFFD"
---*/

assert.sameValue("\udfff\udbff".toWellFormed(), "\ufffd\ufffd", "the well-formed string");
