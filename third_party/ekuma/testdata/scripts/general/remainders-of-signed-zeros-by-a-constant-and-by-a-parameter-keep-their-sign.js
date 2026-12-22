// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Remainders of negative and positive zero by a constant and by a parameter keep the sign of the zero"
---*/

function modK(x) { return x % 5; }
function modV(x, y) { return x % y; }
assert.sameValue(modK(-0), -0, "negative zero by a constant");
assert.sameValue(modK(0), 0, "positive zero by a constant");
assert.sameValue(modV(-0, 5), -0, "negative zero by a parameter");
assert.sameValue(modV(0, 5), 0, "positive zero by a parameter");
