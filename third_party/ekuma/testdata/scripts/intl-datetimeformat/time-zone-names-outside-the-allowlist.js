// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Intl.supportedValuesOf leaves out time zone names such as Factory, SystemV zones and posixrules, and Intl.DateTimeFormat and Temporal.ZonedDateTime.from throw a RangeError for them"
---*/

function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}

const supported = Intl.supportedValuesOf("timeZone");
for (const zone of ["Factory", "factory", "US/Pacific-New", "SystemV/AST4", "posixrules", "localtime"]) {
	assert.sameValue(supported.includes(zone), false);
	assert.sameValue(thrown(() => new Intl.DateTimeFormat("en", {timeZone: zone})), RangeError);
	assert.sameValue(thrown(() => Temporal.ZonedDateTime.from("2024-01-01T00:00:00Z[" + zone + "]")), RangeError);
}
assert.sameValue(supported.includes("UTC"), true);
