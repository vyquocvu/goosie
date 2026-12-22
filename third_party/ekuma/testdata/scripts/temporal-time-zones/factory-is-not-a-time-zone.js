// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Factory is not a supported time zone"
---*/

let error;
try {
	Temporal.ZonedDateTime.from("2020-01-01T00:00:00[Factory]");
} catch (e) {
	error = e;
}
assert.sameValue(error instanceof RangeError, true, "ZonedDateTime.from");
assert.sameValue(Intl.supportedValuesOf("timeZone").includes("Factory"), false, "Intl.supportedValuesOf");
