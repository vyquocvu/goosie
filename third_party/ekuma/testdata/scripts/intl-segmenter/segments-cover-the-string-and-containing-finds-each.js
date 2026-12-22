// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The segments of Intl.Segmenter for each granularity in several locales are nonempty, cover the string in order, and are what containing returns for each of their indices, and containing returns undefined outside the string"
---*/

const locales = ["en", "ja", "zh", "th", "el", "ar"];
const granularities = ["grapheme", "word", "sentence"];
const strings = [
	"",
	"Hello, world! 123 foo.bar baz's.",
	"   \t\r\n  ",
	"ascii prefix 日本語 suffix",
	"e\u0301\u0302 a\u0300b",
	"😀👨\u200d👩\u200d👧\u200d👦👍🏻",
	"\uD800",
	"\uDC00",
	"a\uD800b\uDC00\uD800",
	"a😀\uD800b\uDC00c",
	"ภาษาไทยทดสอบการตัดคำ",
	"東京都渋谷区でテストします。",
	"Γειά σου; Κόσμε! 123·456",
	"مرحبا بالعالم! ١٢٣",
];

for (const locale of locales) {
	for (const granularity of granularities) {
		const segmenter = new Intl.Segmenter(locale, {granularity});
		for (const s of strings) {
			const segments = segmenter.segment(s);
			let index = 0;
			for (const item of segments) {
				assert.sameValue(item.index, index);
				assert.sameValue(item.segment.length > 0, true);
				assert.sameValue(item.input, s);
				assert.sameValue(item.segment, s.slice(index, index + item.segment.length));
				for (let u = item.index; u < item.index + item.segment.length; u++) {
					const c = segments.containing(u);
					assert.sameValue(c.segment, item.segment);
					assert.sameValue(c.index, item.index);
					assert.sameValue(c.input, s);
					assert.sameValue(c.isWordLike, item.isWordLike);
				}
				index += item.segment.length;
			}
			assert.sameValue(index, s.length);
			assert.sameValue(segments.containing(-1), undefined);
			assert.sameValue(segments.containing(s.length), undefined);
		}
	}
}
