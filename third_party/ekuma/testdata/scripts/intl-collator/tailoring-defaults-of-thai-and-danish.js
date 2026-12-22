// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The Thai and Danish defaults for ignorePunctuation and caseFirst apply to the default sort collation only, not to another collation or to search, and Intl.Collator reads its options in order and canonicalizes the order of its extension keys"
---*/

function check(locale, options, expected) {
	const c = new Intl.Collator(locale, options);
	const r = c.resolvedOptions();
	assert.sameValue(r.locale, expected.locale);
	assert.sameValue(r.usage, expected.usage);
	assert.sameValue(r.collation, expected.collation);
	assert.sameValue(r.caseFirst, expected.caseFirst);
	assert.sameValue(r.ignorePunctuation, expected.ignorePunctuation);
	assert.sameValue(Math.sign(c.compare("a-b", "ab")), expected.punctuation);
	assert.sameValue(Math.sign(c.compare("a", "A")), expected.case);
}

// Other collations and search compare like the root.
function plain(locale, usage, collation) {
	return {locale, usage, collation, caseFirst: "false", ignorePunctuation: false, punctuation: -1, case: -1};
}

check("th", undefined, {locale: "th", usage: "sort", collation: "default", caseFirst: "false", ignorePunctuation: true, punctuation: 0, case: -1});
check("th-u-co-emoji", undefined, plain("th-u-co-emoji", "sort", "emoji"));
check("th", {collation: "emoji"}, plain("th", "sort", "emoji"));
check("th-u-co-emoji", {usage: "search"}, plain("th", "search", "default"));
check("da", undefined, {locale: "da", usage: "sort", collation: "default", caseFirst: "upper", ignorePunctuation: false, punctuation: -1, case: 1});
check("da-u-co-emoji", undefined, plain("da-u-co-emoji", "sort", "emoji"));
check("da-u-co-eor", undefined, plain("da-u-co-eor", "sort", "eor"));
check("da", {collation: "emoji"}, plain("da", "sort", "emoji"));
check("da-u-co-emoji", {usage: "search"}, plain("da", "search", "default"));

assert.sameValue(new Intl.Collator("da-u-kn-true-kf-upper-co-emoji").resolvedOptions().locale, "da-u-co-emoji-kf-upper-kn");

const reads = [];
new Intl.Collator("da-u-co-emoji", new Proxy({}, {
	get(target, prop) {
		reads.push(String(prop));
		return undefined;
	},
}));
assert.sameValue(reads.join(), "usage,localeMatcher,collation,numeric,caseFirst,sensitivity,ignorePunctuation");
