// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "NumberFormat.prototype.formatRange emits approximatelySign for collapsed negative accounting ranges"
---*/

const nf = new Intl.NumberFormat("en-US", {
	style: "currency",
	currency: "USD",
	currencySign: "accounting",
});

assert.sameValue(nf.formatRange(-1.002, -1.001), "~($1.00)");

const parts = nf.formatRangeToParts(-1.002, -1.001);
assert.sameValue(parts[0].type, "approximatelySign");
assert.sameValue(parts[0].value, "~");
assert.sameValue(parts[0].source, "shared");
assert.sameValue(parts.map(p => p.value).join(""), "~($1.00)");
assert.sameValue(parts.every(p => p.source === "shared"), true);
