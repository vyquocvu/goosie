// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Intl.Locale.prototype.getHourCycles looks up the preferred hours of und in its region, which only a tag without a region takes from AddLikelySubtags"
---*/

function assertHourCycles(tag, expected) {
	const actual = new Intl.Locale(tag).getHourCycles();
	assert.sameValue(actual.length, expected.length, tag + " length");
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i], tag + "[" + i + "]");
	}
}

assertHourCycles("und", ["h12"]);
assertHourCycles("und-001", ["h23"]);
assertHourCycles("und-Arab", ["h12"]);
assertHourCycles("und-Arab-001", ["h23"]);
assertHourCycles("und-Latn-SY", ["h12"]);
