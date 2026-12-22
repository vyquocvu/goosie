// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Sites that cached reads and additions on ordinary objects see the global object, and class fields defined on it check its properties"
flags: [noRepeat]
noRepeatReason: "it deletes globalThis.Map"
---*/

const g = globalThis;
function readMap(o) { return o.Map; }
function writeUndef(o) { "use strict"; o.undefined = 1; }
readMap({});
writeUndef({});
assert.sameValue(typeof readMap(g), "function", "a cached read of Map");
let writeUndefErr = "";
try {
	writeUndef(g);
} catch (e) {
	writeUndefErr = e.name;
}
assert.sameValue(writeUndefErr, "TypeError", "a cached store to undefined");

class Base { constructor() { return globalThis; } }
class SubUndef extends Base { undefined = 123; }
let fieldUndefErr = "";
try {
	new SubUndef();
} catch (e) {
	fieldUndefErr = e.name;
}
assert.sameValue(fieldUndefErr, "TypeError", "a field named undefined");

class SubMap extends Base { Map = 123; }
new SubMap();
assert.sameValue(delete globalThis.Map, true, "the deletion of a field named Map");
assert.sameValue(typeof globalThis.Map, "undefined", "the type of Map after the deletion");
assert.sameValue(Object.hasOwn(globalThis, "Map"), false, "Map after the deletion");
