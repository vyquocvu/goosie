// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Region overrides and subdivisions with an invalid suffix are ignored, numeric and legacy regions in them are replaced, and maximize and minimize fill in or keep the unknown script Zzzz and region ZZ"
---*/

assert.sameValue(new Intl.Locale("en-GB-u-rg-usd-abc").getWeekInfo().firstDay, 1);
assert.sameValue(new Intl.Locale("en-GB-u-rg-us12345").getWeekInfo().firstDay, 1);
assert.sameValue(new Intl.Locale("en-u-sd-jp13456").getCalendars().join(), "gregory");
assert.sameValue(new Intl.Locale("en-GB-u-rg-840zzzz").getWeekInfo().firstDay, 7);
assert.sameValue(new Intl.Locale("en-u-sd-764zzzz").getCalendars().join(), "buddhist,gregory");
assert.sameValue(new Intl.Locale("en-US-u-rg-ukzzzz").getWeekInfo().firstDay, 1);
assert.sameValue(new Intl.Locale("en-US-u-rg-cn71").toString(), "en-US-u-rg-twzzzz");

assert.sameValue(new Intl.Locale("und-Zzzz-ZZ").maximize().toString(), "en-Latn-US");
assert.sameValue(new Intl.Locale("en-Zzzz").maximize().toString(), "en-Latn-US");
assert.sameValue(new Intl.Locale("en-ZZ").maximize().toString(), "en-Latn-US");
assert.sameValue(new Intl.Locale("ja-Zzzz").minimize().toString(), "ja");
assert.sameValue(new Intl.Locale("xyz-Zzzz-ZZ").maximize().toString(), "xyz-Zzzz-ZZ");
assert.sameValue(new Intl.Locale("ar-Zzzz").getTextInfo().direction, undefined);
assert.sameValue(new Intl.Locale("en-Zzzz").getTextInfo().direction, undefined);
