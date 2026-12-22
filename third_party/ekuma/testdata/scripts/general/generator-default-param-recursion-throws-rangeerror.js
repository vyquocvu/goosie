// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "recursive generator and async generator calls during parameter defaults throw RangeError"
---*/

function* syncGen(x = syncGen()) {
	yield x;
}

let threw = false;
try {
	syncGen();
} catch (e) {
	threw = e instanceof RangeError;
}
assert.sameValue(threw, true);

async function* asyncGen(x = asyncGen()) {
	yield x;
}

threw = false;
try {
	asyncGen();
} catch (e) {
	threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
