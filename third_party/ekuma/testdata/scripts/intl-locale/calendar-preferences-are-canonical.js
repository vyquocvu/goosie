// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Intl.Locale.prototype.getCalendars canonicalizes the calendars of the regional preferences once each, in order"
---*/

const calendars = new Intl.Locale("ar-SA").getCalendars();
assert.sameValue(calendars.join(), "gregory,islamic-umalqura,islamic-civil");
