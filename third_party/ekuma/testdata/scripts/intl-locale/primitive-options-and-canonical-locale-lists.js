// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Intl constructors that coerce options to an object throw a TypeError for null and box other primitives, constructors that require an options object throw a TypeError for every primitive, and Intl.getCanonicalLocales takes a string or an Intl.Locale"
---*/

function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}

const primitives = [true, 1, "", Symbol("s")];
for (const C of [Intl.NumberFormat, Intl.DateTimeFormat, Intl.Collator, Intl.PluralRules, Intl.RelativeTimeFormat, Intl.Locale]) {
	assert.sameValue(thrown(() => new C("en-US", null)), TypeError);
	for (const p of primitives) {
		assert.sameValue(thrown(() => new C("en-US", p)), undefined);
	}
}

Boolean.prototype.useGrouping = false;
try {
	assert.sameValue(new Intl.NumberFormat("en-US", true).format(1234), "1234");
} finally {
	delete Boolean.prototype.useGrouping;
}

for (const C of [Intl.Segmenter, Intl.ListFormat, Intl.DurationFormat]) {
	assert.sameValue(thrown(() => new C("en-US", undefined)), undefined);
	for (const p of [null, ...primitives]) {
		assert.sameValue(thrown(() => new C("en-US", p)), TypeError);
	}
}

const fromLocale = Intl.getCanonicalLocales(new Intl.Locale("en-us"));
assert.sameValue(fromLocale.length, 1);
assert.sameValue(fromLocale[0], "en-US");
const fromString = Intl.getCanonicalLocales("en-us");
assert.sameValue(fromString.length, 1);
assert.sameValue(fromString[0], "en-US");
assert.sameValue(thrown(() => Intl.getCanonicalLocales("not_a_valid_tag!")), RangeError);
