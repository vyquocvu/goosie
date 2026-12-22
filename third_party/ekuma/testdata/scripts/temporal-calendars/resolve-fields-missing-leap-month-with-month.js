// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "NonISOResolveFields compares month with the month that a nonexistent leap monthCode is constrained to"
---*/

function throwsRange(fn) {
	try {
		fn();
		return false;
	} catch (e) {
		return e instanceof RangeError;
	}
}

// Hebrew 5783 is a common year: M05L does not exist and is constrained to M06, month 6.
assert.sameValue(
	Temporal.PlainDate.from(
		{ calendar: "hebrew", year: 5783, monthCode: "M05L", month: 6, day: 1 },
		{ overflow: "constrain" }
	).toString(),
	"2023-02-22[u-ca=hebrew]"
);
assert.sameValue(throwsRange(() => Temporal.PlainDate.from(
	{ calendar: "hebrew", year: 5783, monthCode: "M05L", month: 5, day: 1 },
	{ overflow: "constrain" }
)), true);

// Chinese 2024 is a common year: M02L does not exist and is constrained to M02, month 2.
assert.sameValue(
	Temporal.PlainDate.from(
		{ calendar: "chinese", year: 2024, monthCode: "M02L", month: 2, day: 1 },
		{ overflow: "constrain" }
	).toString(),
	Temporal.PlainDate.from({ calendar: "chinese", year: 2024, monthCode: "M02", day: 1 }).toString()
);
assert.sameValue(throwsRange(() => Temporal.PlainDate.from(
	{ calendar: "chinese", year: 2024, monthCode: "M02L", month: 3, day: 1 },
	{ overflow: "constrain" }
)), true);

// Without month, constrain still maps a missing leap monthCode to its common month.
assert.sameValue(
	Temporal.PlainDate.from(
		{ calendar: "hebrew", year: 5783, monthCode: "M05L", day: 1 },
		{ overflow: "constrain" }
	).toString(),
	"2023-02-22[u-ca=hebrew]"
);

// With overflow: "reject", missing leap monthCode still throws RangeError, with or without a
// month that agrees with the constrained one.
assert.sameValue(throwsRange(() => Temporal.PlainDate.from(
	{ calendar: "hebrew", year: 5783, monthCode: "M05L", day: 1 },
	{ overflow: "reject" }
)), true);
assert.sameValue(throwsRange(() => Temporal.PlainDate.from(
	{ calendar: "hebrew", year: 5783, monthCode: "M05L", month: 6, day: 1 },
	{ overflow: "reject" }
)), true);
