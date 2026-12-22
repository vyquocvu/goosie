// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Locales that write hours with two digits use 2-digit hours only for the numeric hours of the digital style"
---*/

assert.sameValue(new Intl.DurationFormat("lt").format({hours: 1, minutes: 2, seconds: 3}), "1 val. 2 min. 3 sek.");
assert.sameValue(new Intl.DurationFormat("lt", {style: "long"}).resolvedOptions().hours, "long");
assert.sameValue(new Intl.DurationFormat("lt", {hours: "long", minutes: "long"}).resolvedOptions().hours, "long");
assert.sameValue(new Intl.DurationFormat("lt", {style: "digital"}).resolvedOptions().hours, "2-digit");
assert.sameValue(new Intl.DurationFormat("be", {style: "long"}).resolvedOptions().hours, "long");
assert.sameValue(new Intl.DurationFormat("af", {style: "long"}).resolvedOptions().hours, "long");
assert.sameValue(new Intl.DurationFormat("mn", {style: "long"}).resolvedOptions().hours, "long");
