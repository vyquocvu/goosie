// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "exponent selection preserves the sign under directional rounding"
---*/

const format = (notation, roundingMode) => new Intl.NumberFormat("en", {
	notation, roundingMode, maximumFractionDigits: 0,
});

const scientific = format("scientific", "floor");
assert.sameValue(scientific.format(-9.9), "-1E1");
assert.sameValue(format("scientific", "ceil").format(-9.6), "-9E0");
assert.sameValue(format("scientific", "halfFloor").format(-9.5), "-1E1");
assert.sameValue(format("scientific", "halfCeil").format(-9.5), "-9E0");
assert.sameValue(format("engineering", "floor").format(-999.5), "-1E3");
assert.sameValue(format("engineering", "ceil").format(-999.9), "-999E0");
assert.sameValue(format("engineering", "halfFloor").format(-999.5), "-1E3");
assert.sameValue(format("engineering", "halfCeil").format(-999.5), "-999E0");
assert.sameValue(format("compact", "floor").format(-999.9), "-1K");
assert.sameValue(format("compact", "ceil").format(-999.9), "-999");
assert.sameValue(format("compact", "halfFloor").format(-999.5), "-1K");
assert.sameValue(format("compact", "halfCeil").format(-999.5), "-999");

const compact = new Intl.NumberFormat("en", {notation: "compact", roundingMode: "floor"});
assert.sameValue(compact.format(-999999), "-1M");
assert.sameValue(compact.format(-999.5), "-1K");

const parts = scientific.formatToParts(-9.9);
assert.sameValue(parts.find(p => p.type === "integer").value, "1");
assert.sameValue(parts.find(p => p.type === "exponentInteger").value, "1");
assert.sameValue(scientific.formatRange(-9.9, -9.9), "~-1E1");
