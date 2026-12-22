// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Large filters preserve selected values as the match rate and source array change"
---*/

const a = Array(131072).fill(0).map((_, i) => i);
const selected = a.filter((_, i) => i % 16 === 0 || i >= 65536);
const prefix = a.filter((_, i) => i < 20000);
prefix[0] = -1;
assert.sameValue(selected.length, 4096 + 65536);
assert.sameValue(selected[0], 0);
assert.sameValue(selected[4095], 65520);
assert.sameValue(selected[4096], 65536);
assert.sameValue(selected[65535], 126975);
assert.sameValue(selected[65536], 126976);
assert.sameValue(selected.at(-1), 131071);

const marker = {};
const boxes = Array(65537).fill(marker);
const copy = boxes.filter((_, i) => {
	if (i === 65536) boxes.fill(null);
	return true;
});
assert.sameValue(copy[0], marker);
assert.sameValue(copy[65536], marker);
