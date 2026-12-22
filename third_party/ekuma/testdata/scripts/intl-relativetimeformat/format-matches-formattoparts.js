// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "format of Intl.RelativeTimeFormat gives the joined parts of formatToParts for each style, numeric option and unit in several locales, including zeros and large values"
---*/

const locales = ["en-US", "fr-FR", "ar-EG", "ja-JP", "sr-RS", "pl-PL"];
const styles = ["long", "short", "narrow"];
const numerics = ["always", "auto"];
const units = ["year", "month", "day", "hour", "second"];
const values = [0, -0, 1, -1, 2, -2, 1e20, -1e20, 1e25, -1e25];

for (const locale of locales) {
	for (const style of styles) {
		for (const numeric of numerics) {
			const rtf = new Intl.RelativeTimeFormat(locale, {style, numeric});
			for (const unit of units) {
				for (const v of values) {
					assert.sameValue(rtf.formatToParts(v, unit).map((p) => p.value).join(""), rtf.format(v, unit));
				}
			}
		}
	}
}
