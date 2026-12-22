// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A callback that adds the empty string to either side of a number gives the string of the number around each count of digits up to nine characters"
---*/

const numbers = [9, 10, 105, 999, 1000, 99999999, -9999999, -10000000, -0, 12.5];
const rightEmpty = numbers.map(n => n + "").join(",");
const leftEmpty = numbers.map(n => "" + n).join(",");
const strings = "9,10,105,999,1000,99999999,-9999999,-10000000,0,12.5";
assert.sameValue(rightEmpty, strings, "the empty string on the right");
assert.sameValue(leftEmpty, strings, "the empty string on the left");
