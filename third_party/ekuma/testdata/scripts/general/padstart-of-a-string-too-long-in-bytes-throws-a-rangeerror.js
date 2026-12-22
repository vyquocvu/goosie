// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "padStart throws a RangeError for a result of 2 ** 29 code units that takes three bytes each"
---*/

let error;
try {
	"".padStart(1 << 29, "一");
} catch (e) {
	error = e;
}
assert.sameValue(error instanceof RangeError, true);
