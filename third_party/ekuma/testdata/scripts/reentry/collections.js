// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Map and Set methods see a collection that user code changes"
---*/

function assertEqual(actual, expected) {
	if (Array.isArray(expected)) {
		assert.sameValue(Array.isArray(actual), true);
		assert.sameValue(actual.length, expected.length);
		for (let i = 0; i < expected.length; i++) {
			assertEqual(actual[i], expected[i]);
		}
		return;
	}
	assert.sameValue(actual, expected);
}

function check(name, expected, f) {
	assertEqual(f(), expected);
}

check("Map from entries with a getter that reads the Map", [[0, 0], [1, 1]], function () {
	let made;
	class M extends Map {
		set(k, v) { made = this; return super.set(k, v); }
	}
	const entry = [1, 1];
	Object.defineProperty(entry, 1, { get() { return made ? made.size : -1; } });
	return [...new M([[0, 0], entry])];
});
check("Map.prototype.forEach with a callback that clears the Map", [1, 3], function () {
	const m = new Map([[1, 1], [2, 2]]);
	const keys = [];
	m.forEach((v, k) => {
		keys.push(k);
		if (k === 1) {
			m.clear();
			m.set(3, 3);
		}
	});
	return keys;
});
check("getOrInsertComputed with a callback that inserts the key", 6, function () {
	const m = new Map();
	m.getOrInsertComputed(1, () => { m.set(1, 5); return 6; });
	return m.get(1);
});
check("intersection with a method that changes the Set", [1, 3, 9], function () {
	const s = new Set([1, 2, 3]);
	return [...s.intersection({ size: 9, has() { s.delete(2); s.add(9); return true; }, keys() {} })];
});
check("intersection keeps the current value when has deletes it", [1, 2], function () {
	const s = new Set([1, 2]);
	return [...s.intersection({
		size: 2,
		has(x) {
			if (x === 1) s.delete(x);
			return true;
		},
		keys() {},
	})];
});
check("intersection revisits a re-added value but includes it once", [[1, 2, 1], [1, 2]], function () {
	const s = new Set([1, 2]);
	const visited = [];
	const result = s.intersection({
		size: 2,
		has(x) {
			visited.push(x);
			if (visited.length === 1) {
				s.delete(x);
				s.add(x);
			}
			return true;
		},
		keys() {},
	});
	return [visited, [...result]];
});
check("intersection of equal-sized Sets follows receiver order", [1, 2], function () {
	return [...new Set([1, 2, 3]).intersection(new Set([2, 1, 4]))];
});
check("difference with a method that clears the Set", [2, 3], function () {
	const s = new Set([1, 2, 3]);
	return [...s.difference({ size: 9, has(x) { s.clear(); return x === 1; }, keys() {} })];
});
check("isSubsetOf with a method that adds to the Set", [true, [1, 2, 3, 4, 5, 6, 7]], function () {
	const s = new Set([1, 2]);
	const subset = s.isSubsetOf({ size: 9, has(x) { if (x < 6) s.add(x + 2); return true; }, keys() {} });
	return [subset, [...s]];
});
check("symmetricDifference with a method that deletes from the Set", [2, 3, 1, 4], function () {
	const s = new Set([1, 2, 3]);
	return [...s.symmetricDifference({
		size: 1,
		has() {},
		keys() { s.delete(1); return [1, 4, 4][Symbol.iterator](); },
	})];
});
check("union with a getter and a method that add to the Set", [1, 5, 6, 7], function () {
	const s = new Set([1]);
	return [...s.union({
		get size() { s.add(5); return 1; },
		has() {},
		keys() { s.add(6); return [7][Symbol.iterator](); },
	})];
});
