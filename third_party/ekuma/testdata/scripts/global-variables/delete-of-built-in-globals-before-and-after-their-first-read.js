// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "delete removes a built-in global before and after its first read, and throws in strict code for a non-configurable one"
---*/

function testPending(g) {
	"use strict";
	Math.abs(1);
	let nanErr = "";
	try {
		delete g.NaN;
	} catch (e) {
		nanErr = e.name;
	}
	const delSet = delete g.Set;
	return [nanErr, delSet, Object.hasOwn(g, "Set")];
}
function testMat(g) {
	g.Map;
	Math.abs(1);
	return [delete g.Map, Object.getOwnPropertyNames(g).includes("Map"), Object.hasOwn(g, "Map")];
}
const pending = testPending(globalThis);
assert.sameValue(pending[0], "TypeError", "the deletion of NaN in strict code");
assert.sameValue(pending[1], true, "the deletion of Set before its first read");
assert.sameValue(pending[2], false, "Set after the deletion");
const materialized = testMat(globalThis);
assert.sameValue(materialized[0], true, "the deletion of Map after its first read");
assert.sameValue(materialized[1], false, "Map in the own property names after the deletion");
assert.sameValue(materialized[2], false, "Map after the deletion");
