// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "BigInt literals whose magnitudes end at or cross the boundaries of 32-bit and 64-bit words"
---*/

assert.sameValue(0x0n, 0n);
assert.sameValue(0x0000_0000_0000_0000_0000_0001n, 1n);
assert.sameValue(0xffffffffn, 2n ** 32n - 1n);
assert.sameValue(0x1_0000_0000n, 2n ** 32n);
assert.sameValue(0x7fffffffffffffffn, 2n ** 63n - 1n);
assert.sameValue(0xffffffffffffffffn, 2n ** 64n - 1n);
assert.sameValue(0x10000000000000000n, 2n ** 64n);
assert.sameValue(0x1000000000000000000000000n, 2n ** 96n);
assert.sameValue(0xfedcba9876543210fedcba9876543210n, (0xfedcba9876543210n << 64n) + 0xfedcba9876543210n);
assert.sameValue(-0x10000000000000000n, -(2n ** 64n));

// The other radices give the same values.
assert.sameValue(18446744073709551616n, 2n ** 64n);
assert.sameValue(0o2000000000000000000000n, 2n ** 64n);
assert.sameValue(0b1_0000000000000000000000000000000000000000000000000000000000000000n, 2n ** 64n);

// A BigInt property name is the decimal string of its value.
assert.sameValue({ 0x10000000000000000n: 1 }["18446744073709551616"], 1);
assert.sameValue(class { static 0x10n() {} }[16].name, "16");
