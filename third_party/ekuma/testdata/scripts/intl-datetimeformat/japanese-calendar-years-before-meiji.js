// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The Japanese calendar names years before the Meiji era with the Gregorian eras, so 1 CE and 1 BCE are years 1 of 西暦 and 紀元前"
---*/

const dtf = new Intl.DateTimeFormat("ja-JP-u-ca-japanese", {timeZone: "UTC", dateStyle: "long"});
const year = (d) => dtf.formatToParts(d).find((p) => p.type === "year").value;

const ce1 = new Date("0001-06-15T00:00:00Z");
assert.sameValue(dtf.format(ce1), "西暦1年6月15日");
assert.sameValue(year(ce1), "1");

const bce1 = new Date("0000-06-15T00:00:00Z");
assert.sameValue(dtf.format(bce1), "紀元前1年6月15日");
assert.sameValue(year(bce1), "1");

const reiwa1 = new Date("2019-06-15T00:00:00Z");
assert.sameValue(dtf.format(reiwa1), "令和元年6月15日");
assert.sameValue(year(reiwa1), "元");
