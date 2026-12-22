// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: Intl validates identifier syntax after coercion and trims Unicode whitespace on numeric strings
---*/

function expectThrows(ctor, fn) {
    let caught;
    try { fn(); } catch (e) { caught = e; }
    assert.sameValue(caught instanceof ctor, true);
}

const bad = "\ud800".repeat(4096);
const nf = new Intl.NumberFormat("en");
assert.sameValue(nf.format("\uFEFF\u2028 42\u00A0"), "42");
assert.sameValue(nf.format("1" + bad), nf.format(NaN));
expectThrows(RangeError, () => nf.formatRange(bad, 0));
expectThrows(RangeError, () => new Intl.NumberFormat("en", {useGrouping: bad}));
expectThrows(RangeError, () => new Intl.NumberFormat("en", {numberingSystem: bad}));
expectThrows(RangeError, () => new Intl.RelativeTimeFormat("en").format(0, bad));
expectThrows(RangeError, () => new Intl.DisplayNames("en", {type: "language"}).of(bad));
expectThrows(RangeError, () => Intl.getCanonicalLocales([bad]));
expectThrows(RangeError, () => new Intl.DateTimeFormat("en", {timeZone: bad}));
expectThrows(RangeError, () => new Intl.DurationFormat("en").format(bad));
let calls = 0;
expectThrows(TypeError, () => new Intl.Locale({toString() { calls++; return bad; }}, null));
assert.sameValue(calls, 1);
