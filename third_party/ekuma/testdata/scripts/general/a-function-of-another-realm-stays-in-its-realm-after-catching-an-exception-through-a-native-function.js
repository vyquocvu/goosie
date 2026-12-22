// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "A function of another realm continues in its own realm after catching an exception that passed through a native function"
---*/

const other = $262.createRealm().global;
const throws = function () {
	[1].forEach(function () {
		throw 1;
	});
};
const catches = other.Function("f", "try { f(); } catch (e) {} try { null.x; } catch (e) { return e; }");
assert.sameValue(catches(throws) instanceof other.TypeError, true);
