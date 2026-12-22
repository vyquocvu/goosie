// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Atomics.pause ignores arguments"
flags: [noStrict]
---*/

assert.sameValue(Atomics.pause(Symbol()), undefined);
