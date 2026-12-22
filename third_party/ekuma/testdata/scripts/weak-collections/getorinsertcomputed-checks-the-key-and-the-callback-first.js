// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "WeakMap.prototype.getOrInsertComputed throws a TypeError for a key that cannot be held weakly without calling the callback, and for a callback that is not callable even when the key is present"
---*/

function thrown(f) {
	try {
		f();
	} catch (e) {
		return e.constructor;
	}
	return undefined;
}

let called = false;
assert.sameValue(thrown(() => new WeakMap().getOrInsertComputed(1, () => {
	called = true;
})), TypeError);
assert.sameValue(called, false);

assert.sameValue(thrown(() => new WeakMap().getOrInsertComputed(1, null)), TypeError);

const wm = new WeakMap();
const key = {};
wm.set(key, 42);
assert.sameValue(thrown(() => wm.getOrInsertComputed(key, null)), TypeError);
