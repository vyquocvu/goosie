// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func evalBuiltinScript(t *testing.T, cx *engine.ExecutionContext, name, src string) value.Value {
	t.Helper()
	s, err := cx.ParseScript(nil, name, wtf8.String(src))
	if err != nil {
		t.Fatalf("ParseScript(%s): %v", name, err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation(%s): %v", name, err)
	}
	return v
}

func TestArrayIterationRepresentations(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	fixtures := evalBuiltinScript(t, cx, "fixtures.js", `
		const packedInts = [];
		for (let i = 0; i < 200; i++) packedInts.push(i);
		const packedNums = [];
		for (let i = 0; i < 200; i++) packedNums.push(i + 0.5);
		const boxed = [];
		for (let i = 0; i < 20; i++) boxed.push(i % 2 === 0 ? "v" + i : i);
		const sparse = new Array(6);
		sparse[1] = 10;
		sparse[4] = 40;
		({ packedInts, packedNums, boxed, sparse });
	`).Object()

	getFixture := func(name string) *value.Object {
		t.Helper()
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(fixtures, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getFixture("packedInts")).IsPackedInts() {
		t.Fatal("packedInts fixture is not PackedInts")
	}
	if !arrayPackingOf(getFixture("packedNums")).IsPackedNums() {
		t.Fatal("packedNums fixture is not PackedNums")
	}
	if arrayPackingOf(getFixture("boxed")).IsPacked() {
		t.Fatal("boxed fixture is unexpectedly packed")
	}
	if arrayPackingOf(getFixture("sparse")).IsPacked() {
		t.Fatal("sparse fixture is unexpectedly packed")
	}

	got := evalBuiltinScript(t, cx, "iter.js", `
		function checkDense(arr, expectSum, matchPred, matchCount, someTarget, everyFailAt) {
			const ctx = { mul: 1 };
			let forEachSum = 0;
			let forEachCount = 0;
			arr.forEach(function (v, i, self) {
				if (self !== arr || this !== ctx) throw new Error("bad receiver/thisArg in forEach");
				if (arr[i] !== v) throw new Error("index mismatch in forEach at " + i);
				forEachSum += v * this.mul;
				forEachCount++;
			}, ctx);
			if (forEachCount !== arr.length || forEachSum !== expectSum) {
				throw new Error("forEach mismatch: count=" + forEachCount + " sum=" + forEachSum);
			}

			const mapped = arr.map(function (v, i, self) {
				if (self !== arr || this !== ctx) throw new Error("bad receiver/thisArg in map");
				return v + i;
			}, ctx);
			if (mapped.length !== arr.length || mapped[0] !== arr[0] || mapped[arr.length - 1] !== arr[arr.length - 1] + (arr.length - 1)) {
				throw new Error("map mismatch");
			}

			const filtered = arr.filter(function (v, i, self) {
				if (self !== arr || this !== ctx) throw new Error("bad receiver/thisArg in filter");
				return matchPred(v, i);
			}, ctx);
			if (filtered.length !== matchCount) {
				throw new Error("filter count mismatch: got " + filtered.length + " want " + matchCount);
			}

			let someCalls = 0;
			const found = arr.some(function (v, i, self) {
				if (self !== arr || this !== ctx) throw new Error("bad receiver/thisArg in some");
				someCalls++;
				return v === someTarget;
			}, ctx);
			if (!found || someCalls !== arr.indexOf(someTarget) + 1) {
				throw new Error("some mismatch: found=" + found + " calls=" + someCalls);
			}
			if (arr.some(() => false)) {
				throw new Error("some false mismatch");
			}

			let everyCalls = 0;
			const allMatch = arr.every(function (v, i, self) {
				if (self !== arr || this !== ctx) throw new Error("bad receiver/thisArg in every");
				everyCalls++;
				return i < everyFailAt;
			}, ctx);
			if (allMatch || everyCalls !== everyFailAt + 1) {
				throw new Error("every mismatch: allMatch=" + allMatch + " calls=" + everyCalls);
			}
			if (!arr.every(() => true)) {
				throw new Error("every true mismatch");
			}
		}

		// PackedInts: 0..199, sum = 19900
		checkDense(packedInts, 19900, (v) => v % 2 === 0, 100, 137, 50);

		// PackedNums: 0.5..199.5, sum = 20000
		checkDense(packedNums, 20000, (v) => v >= 100, 100, 137.5, 40);

		// Boxed: mixed strings and numbers
		{
			const seen = [];
			boxed.forEach((v, i) => seen.push(i + ":" + v));
			if (seen.length !== 20 || seen[0] !== "0:v0" || seen[1] !== "1:1" || seen[19] !== "19:19") {
				throw new Error("boxed forEach mismatch");
			}
			const mapped = boxed.map((v, i) => typeof v === "string" ? v.toUpperCase() : v * 2);
			if (mapped[0] !== "V0" || mapped[1] !== 2 || mapped[18] !== "V18" || mapped[19] !== 38) {
				throw new Error("boxed map mismatch");
			}
			const numsOnly = boxed.filter((v) => typeof v === "number");
			if (numsOnly.length !== 10 || numsOnly[0] !== 1 || numsOnly[9] !== 19) {
				throw new Error("boxed filter mismatch");
			}
			if (!boxed.some((v) => v === "v14") || boxed.some((v) => v === "missing")) {
				throw new Error("boxed some mismatch");
			}
			if (!boxed.every((v) => v !== null) || boxed.every((v) => typeof v === "string")) {
				throw new Error("boxed every mismatch");
			}
		}

		// Sparse without inherited holes: only indices 1 and 4 are visited.
		{
			const visited = [];
			sparse.forEach((v, i) => visited.push(i + "=" + v));
			if (visited.join(",") !== "1=10,4=40") {
				throw new Error("sparse forEach: " + visited.join(","));
			}
			const mapped = sparse.map((v) => v + 1);
			if (mapped.length !== 6 || (0 in mapped) || mapped[1] !== 11 || (2 in mapped) || mapped[4] !== 41 || (5 in mapped)) {
				throw new Error("sparse map holes not preserved");
			}
			const filtered = sparse.filter((v) => v > 0);
			if (filtered.length !== 2 || filtered[0] !== 10 || filtered[1] !== 40) {
				throw new Error("sparse filter mismatch");
			}
			if (!sparse.some((v, i) => i === 4 && v === 40) || sparse.some((v) => v === undefined)) {
				throw new Error("sparse some mismatch");
			}
			if (!sparse.every((v) => typeof v === "number")) {
				throw new Error("sparse every mismatch");
			}
		}

		// Sparse with holes inheriting from Array.prototype.
		Array.prototype[2] = 200;
		Object.defineProperty(Array.prototype, 5, {
			configurable: true,
			get() { return 500; },
		});
		try {
			const visited = [];
			sparse.forEach((v, i) => visited.push(i + "=" + v));
			if (visited.join(",") !== "1=10,2=200,4=40,5=500") {
				throw new Error("inherited sparse forEach: " + visited.join(","));
			}
			const mapped = sparse.map((v) => v * 2);
			if (mapped.length !== 6 || (0 in mapped) || mapped[1] !== 20 || mapped[2] !== 400 || (3 in mapped) || mapped[4] !== 80 || mapped[5] !== 1000) {
				throw new Error("inherited sparse map mismatch");
			}
			const filtered = sparse.filter((v) => v >= 100);
			if (filtered.length !== 2 || filtered[0] !== 200 || filtered[1] !== 500) {
				throw new Error("inherited sparse filter mismatch: " + filtered.join(","));
			}
			if (!sparse.some((v) => v === 200)) {
				throw new Error("inherited sparse some mismatch");
			}
			if (sparse.every((v) => v < 500)) {
				throw new Error("inherited sparse every mismatch");
			}
		} finally {
			delete Array.prototype[2];
			delete Array.prototype[5];
		}

		"ok";
	`)
	if got.String() != "ok" {
		t.Fatalf("got %q, want ok", got.String())
	}
}

func TestArrayFilterFastPathAndSpecies(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "filter.js", `
		// 1. Plain arrays: empty, packed int result, packed float result, boxed result.
		const srcInts = [];
		for (let i = 0; i < 300; i++) srcInts.push(i);
		const emptyRes = srcInts.filter(() => false);
		if (!Array.isArray(emptyRes) || emptyRes.length !== 0) {
			throw new Error("empty filter result");
		}
		const intRes = srcInts.filter((v) => v % 2 === 0);
		if (intRes.length !== 150 || intRes[0] !== 0 || intRes[149] !== 298) {
			throw new Error("int filter result mismatch");
		}
		const srcNums = [];
		for (let i = 0; i < 200; i++) srcNums.push(i + 0.25);
		const numRes = srcNums.filter((v) => v < 150);
		if (numRes.length !== 150 || numRes[0] !== 0.25 || numRes[149] !== 149.25) {
			throw new Error("num filter result mismatch");
		}
		const mixedRes = [1, "a", true, null, undefined, { x: 1 }].filter((_, i) => i % 2 === 1);
		if (mixedRes.length !== 3 || mixedRes[0] !== "a" || mixedRes[1] !== null || mixedRes[2].x !== 1) {
			throw new Error("mixed filter result mismatch");
		}

		// 2. Subclass of Array.
		class SubArray extends Array {}
		const sub = new SubArray(1, 2, 3, 4);
		const subRes = sub.filter((x) => x % 2 === 0);
		if (!(subRes instanceof SubArray) || subRes.length !== 2 || subRes[0] !== 2 || subRes[1] !== 4) {
			throw new Error("SubArray filter mismatch");
		}

		// 3. Custom Symbol.species.
		const speciesCalls = [];
		class SpeciesArray extends Array {
			static get [Symbol.species]() {
				return function CustomCtor(len) {
					speciesCalls.push(len);
					return { tag: "custom", initialLen: len };
				};
			}
		}
		const sp = new SpeciesArray(10, 20, 30);
		const spRes = sp.filter((x) => x >= 20);
		if (speciesCalls.join(",") !== "0" || spRes.tag !== "custom" || spRes[0] !== 20 || spRes[1] !== 30 || (2 in spRes)) {
			throw new Error("custom species filter mismatch");
		}

		// Symbol.species returning null falls back to plain Array.
		class NullSpeciesArray extends Array {
			static get [Symbol.species]() { return null; }
		}
		const nullSpRes = new NullSpeciesArray(1, 2, 3).filter((x) => x > 1);
		if (Object.getPrototypeOf(nullSpRes) !== Array.prototype || nullSpRes instanceof NullSpeciesArray || nullSpRes.join(",") !== "2,3") {
			throw new Error("null species filter mismatch");
		}

		// Non-constructor species throws TypeError.
		class BadSpeciesArray extends Array {
			static get [Symbol.species]() { return {}; }
		}
		let threwTypeError = false;
		try {
			new BadSpeciesArray(1).filter(() => true);
		} catch (e) {
			threwTypeError = e instanceof TypeError;
		}
		if (!threwTypeError) {
			throw new Error("expected TypeError for non-constructor species");
		}

		// Non-Array receiver uses ArraySpeciesCreate -> plain Array.
		const arrayLikeRes = Array.prototype.filter.call({ length: 4, 0: "a", 2: "c", 3: "d" }, (v) => v !== "c");
		if (!Array.isArray(arrayLikeRes) || arrayLikeRes.join(",") !== "a,d") {
			throw new Error("array-like filter mismatch");
		}

		// Receiver with own constructor property bypasses plain fast path.
		const ownCtorArr = [1, 2, 3];
		ownCtorArr.constructor = { [Symbol.species]: function () { return { ownCtor: true }; } };
		const ownCtorRes = ownCtorArr.filter((x) => x > 1);
		if (!ownCtorRes.ownCtor || ownCtorRes[0] !== 2 || ownCtorRes[1] !== 3) {
			throw new Error("own constructor filter mismatch");
		}

		// 4. Callbacks mutating the receiver during iteration.
		{
			// Push, overwrite upcoming element, delete upcoming element, shrink length.
			const a = [1, 2, 3, 4, 5, 6];
			const out = a.filter((v, i, arr) => {
				if (i === 0) {
					arr.push(999);        // past captured length, must not be visited
					arr[1] = 20;          // updated before visited
					delete arr[2];        // becomes hole, must be skipped
				}
				if (i === 3) {
					arr.length = 4;       // truncates indices 4 and 5
				}
				return true;
			});
			if (out.join(",") !== "1,20,4") {
				throw new Error("receiver mutation filter mismatch: " + out.join(","));
			}
		}
		{
			// Mutating PackedInts receiver into boxed and adding own constructor mid-iteration.
			const a = [];
			for (let i = 0; i < 160; i++) a.push(i);
			const out = a.filter((v, i, arr) => {
				if (i === 5) {
					arr[10] = "boxed";
					arr.constructor = {
						[Symbol.species]() { throw new Error("species must not be re-evaluated"); },
					};
				}
				return i === 5 || i === 10 || i === 159;
			});
			if (!Array.isArray(out) || out.length !== 3 || out[0] !== 5 || out[1] !== "boxed" || out[2] !== 159) {
				throw new Error("mid-iteration repr/ctor mutation mismatch: " + out.join(","));
			}
		}

		// 5. Callbacks mutating Array.prototype during iteration.
		{
			let protoSetterCalls = 0;
			const a = [10, , 30, 40]; // index 1 is a hole
			let out;
			try {
				out = a.filter((v, i) => {
					if (i === 0) {
						// Define a setter at index 0 on Array.prototype: CreateDataPropertyOrThrow
						// on the result array must NOT invoke it, and adding index 1 on Array.prototype
						// makes the hole at a[1] visible when iteration reaches index 1.
						Object.defineProperty(Array.prototype, 0, {
							configurable: true,
							set() { protoSetterCalls++; },
							get() { return -1; },
						});
						Array.prototype[1] = 20;
					}
					return true;
				});
			} finally {
				delete Array.prototype[0];
				delete Array.prototype[1];
			}
			if (protoSetterCalls !== 0) {
				throw new Error("Array.prototype setter was called " + protoSetterCalls + " times");
			}
			if (out.join(",") !== "10,20,30,40") {
				throw new Error("Array.prototype mutation filter mismatch: " + out.join(","));
			}
		}

		// Mutating Array.prototype.constructor and Array[Symbol.species] mid-iteration must not affect result.
		{
			const origCtor = Array.prototype.constructor;
			const origSpecies = Object.getOwnPropertyDescriptor(Array, Symbol.species);
			let out;
			try {
				out = [1, 2, 3].filter((v, i) => {
					if (i === 0) {
						Array.prototype.constructor = function () { throw new Error("should not call mutated ctor"); };
						Object.defineProperty(Array, Symbol.species, {
							configurable: true,
							get() { throw new Error("should not read mutated species"); },
						});
					}
					return v >= 2;
				});
			} finally {
				Array.prototype.constructor = origCtor;
				Object.defineProperty(Array, Symbol.species, origSpecies);
			}
			if (!Array.isArray(out) || out.join(",") !== "2,3") {
				throw new Error("mid-iteration Array.prototype.constructor mutation mismatch");
			}
		}

		({ intRes, numRes, mixedRes });
	`).Object()

	getRes := func(name string) *value.Object {
		t.Helper()
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getRes("intRes")).IsPackedInts() {
		t.Errorf("intRes is not PackedInts (PackedNums=%t)", arrayPackingOf(getRes("intRes")).IsPackedNums())
	}
	if !arrayPackingOf(getRes("numRes")).IsPackedNums() {
		t.Errorf("numRes is not PackedNums (PackedInts=%t)", arrayPackingOf(getRes("numRes")).IsPackedInts())
	}
	if arrayPackingOf(getRes("mixedRes")).IsPacked() {
		t.Errorf("mixedRes is unexpectedly packed")
	}
}

func TestArrayPackedResults(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "packed.js", `
		const ints = [];
		for (let i = 0; i < 200; i++) ints[i] = i;
		const prefix = new Array(200);
		prefix[0] = 1;
		prefix[1] = 2;
		prefix[2] = 3;
		function byPush(n, d) {
			const a = [];
			for (let i = 0; i < n; i++) a.push(i + d);
			return a;
		}
		// Later calls reserve room from the lengths that these calls reach.
		byPush(200, 0);
		byPush(200, 0);
		function byPushThen(n, last) {
			const a = [];
			for (let i = 0; i < n - 1; i++) a.push(i);
			a.push(last);
			return a;
		}
		// These calls add a string to unboxed numbers.
		byPushThen(30, "s");
		byPushThen(30, "s");
		({
			pushAfterString: byPushThen(30, 29),
			fillInts: new Array(1000).fill(0),
			fillShort: new Array(100).fill(0),
			fillNums: new Array(1000).fill(0.5),
			fillPrefix: prefix.fill(4, 3),
			mapInts: ints.map((v) => v + 1),
			mapNums: ints.map((v) => v + 0.5),
			pushInts: byPush(200, 0),
			pushNums: byPush(200, 0.5),
		});
	`).Object()

	for _, tc := range []struct {
		name string
		ints bool
	}{
		{
			name: "fillInts",
			ints: true,
		},
		{
			name: "fillShort",
			ints: false,
		},
		{
			name: "fillNums",
			ints: false,
		},
		{
			name: "fillPrefix",
			ints: true,
		},
		{
			name: "mapInts",
			ints: true,
		},
		{
			name: "mapNums",
			ints: false,
		},
		{
			name: "pushInts",
			ints: true,
		},
		{
			name: "pushNums",
			ints: false,
		},
	} {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(tc.name)))).Object())
		})
		if got, want := raw.IsPackedInts(), tc.ints; got != want || !raw.IsPacked() {
			t.Errorf("%s: PackedInts %t, PackedNums %t, want PackedInts %t", tc.name, got, raw.IsPackedNums(), want)
		}
	}

	// Pushes in a closure that added a value other than a number to unboxed numbers reserve
	// boxed room.
	var raw arrayPacking
	cx.Run(func() {
		raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String("pushAfterString")))).Object())
	})
	if raw.IsPacked() {
		t.Errorf("pushAfterString: PackedInts %t, PackedNums %t, want boxed", raw.IsPackedInts(), raw.IsPackedNums())
	}
}

func TestArrayToSortedAndIteratorToArray(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "tosorted_iter.js", `
		const dense = [3, 1, 2];
		const sorted = dense.toSorted((a, b) => a - b);
		if (dense.join(",") !== "3,1,2" || sorted.join(",") !== "1,2,3") {
			throw new Error("dense toSorted failed");
		}

		const withUndef = [undefined, 3, undefined, 1, 2, undefined];
		const sortedUndef = withUndef.toSorted((a, b) => a - b);
		if (sortedUndef.length !== 6 || sortedUndef[0] !== 1 || sortedUndef[1] !== 2 || sortedUndef[2] !== 3 ||
			sortedUndef[3] !== undefined || sortedUndef[4] !== undefined || sortedUndef[5] !== undefined ||
			!(3 in sortedUndef) || !(5 in sortedUndef)) {
			throw new Error("withUndef toSorted failed");
		}

		const allUndef = [undefined, undefined];
		const sortedAllUndef = allUndef.toSorted();
		if (sortedAllUndef.length !== 2 || sortedAllUndef[0] !== undefined || sortedAllUndef[1] !== undefined) {
			throw new Error("allUndef toSorted failed");
		}

		if ([].toSorted().length !== 0) {
			throw new Error("empty toSorted failed");
		}

		const mutated = [3, 1, 2];
		const sortedMutated = mutated.toSorted((a, b) => {
			mutated[0] = 99;
			return a - b;
		});
		if (sortedMutated.join(",") !== "1,2,3" || mutated[0] !== 99) {
			throw new Error("mutated source toSorted failed");
		}

		const sparse = [3, , 1];
		const sortedSparse = sparse.toSorted((a, b) => a - b);
		if (sortedSparse.length !== 3 || sortedSparse[0] !== 1 || sortedSparse[1] !== 3 ||
			sortedSparse[2] !== undefined || !(2 in sortedSparse)) {
			throw new Error("sparse toSorted failed");
		}

		const arrayLike = { length: 3, 0: 3, 1: undefined, 2: 1 };
		const sortedLike = Array.prototype.toSorted.call(arrayLike, (a, b) => a - b);
		if (sortedLike.length !== 3 || sortedLike[0] !== 1 || sortedLike[1] !== 3 || sortedLike[2] !== undefined) {
			throw new Error("arrayLike toSorted failed");
		}

		const emptyIter = [].values().toArray();
		if (emptyIter.length !== 0) {
			throw new Error("empty iterator.toArray failed");
		}

		const srcInts = [];
		for (let i = 0; i < 200; i++) srcInts.push(i);
		const iterInts = srcInts.values().toArray();
		if (iterInts.length !== 200 || iterInts[0] !== 0 || iterInts[199] !== 199) {
			throw new Error("iterInts failed");
		}

		const srcNums = [];
		for (let i = 0; i < 200; i++) srcNums.push(i + 0.5);
		const iterNums = srcNums.values().toArray();
		if (iterNums.length !== 200 || iterNums[0] !== 0.5 || iterNums[199] !== 199.5) {
			throw new Error("iterNums failed");
		}

		const iterMixed = [1, "a", 2].values().toArray();
		if (iterMixed.length !== 3 || iterMixed[0] !== 1 || iterMixed[1] !== "a" || iterMixed[2] !== 2) {
			throw new Error("iterMixed failed");
		}

		({ iterInts, iterNums, iterMixed });
	`).Object()

	checkRaw := func(name string) arrayPacking {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(name)))).Object())
		})
		return raw
	}
	if raw := checkRaw("iterInts"); !raw.IsPackedInts() {
		t.Errorf("iterInts: PackedInts %t, PackedNums %t, want PackedInts", raw.IsPackedInts(), raw.IsPackedNums())
	}
	if raw := checkRaw("iterNums"); !raw.IsPackedNums() {
		t.Errorf("iterNums: PackedInts %t, PackedNums %t, want PackedNums", raw.IsPackedInts(), raw.IsPackedNums())
	}
	if raw := checkRaw("iterMixed"); raw.IsPacked() {
		t.Errorf("iterMixed: PackedInts %t, PackedNums %t, want boxed", raw.IsPackedInts(), raw.IsPackedNums())
	}
}

func TestArrayBuilderPromotion(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "array_builder_promotion.js", `
		function* genInts(n) {
			for (let i = 0; i < n; i++) yield i;
		}
		function* genFloats(n) {
			for (let i = 0; i < n; i++) yield i + 0.5;
		}
		function* genNegZero(n, negIdx) {
			for (let i = 0; i < n; i++) yield i === negIdx ? -0 : i;
		}
		function* genFloatAt(n, floatIdx) {
			for (let i = 0; i < n; i++) yield i === floatIdx ? i + 0.5 : i;
		}
		function* genStrings(n) {
			for (let i = 0; i < n; i++) yield "s" + i;
		}
		function* genMixedAt(n, strIdx) {
			for (let i = 0; i < n; i++) yield i === strIdx ? "x" : i;
		}

		const toArrayInts128 = genInts(128).toArray();
		const toArrayInts1000 = genInts(1000).toArray();
		const toArrayInts16 = genInts(16).toArray();
		const toArrayInts17 = genInts(17).toArray();
		const toArrayFloats17 = genFloats(17).toArray();
		const toArrayFloats200 = genFloats(200).toArray();
		const toArrayNegZeroEarly = genNegZero(200, 5).toArray();
		const toArrayNegZeroMid = genNegZero(200, 20).toArray();
		const toArrayNegZeroAt128 = genNegZero(200, 128).toArray();
		const toArrayFloatAt16 = genFloatAt(200, 16).toArray();
		const toArrayFloatAt128 = genFloatAt(200, 128).toArray();
		const toArrayFloatAt150 = genFloatAt(200, 150).toArray();
		const toArrayStrings200 = genStrings(200).toArray();
		const toArrayMixedAt10 = genMixedAt(200, 10).toArray();
		const toArrayMixedAt150 = genMixedAt(200, 150).toArray();

		const fromGenInts128 = Array.from(genInts(128));
		const fromGenInts1000 = Array.from(genInts(1000));
		const fromGenInts16 = Array.from(genInts(16));
		const fromGenFloats17 = Array.from(genFloats(17));
		const fromGenFloats200 = Array.from(genFloats(200));
		const fromGenNegZero = Array.from(genNegZero(200, 20));
		const fromGenStrings200 = Array.from(genStrings(200));
		const fromGenMixedAt10 = Array.from(genMixedAt(200, 10));

		if (toArrayInts128.length !== 128 || toArrayInts128[0] !== 0 || toArrayInts128[127] !== 127) {
			throw new Error("toArrayInts128 values mismatch");
		}
		if (toArrayInts1000.length !== 1000 || toArrayInts1000[999] !== 999) {
			throw new Error("toArrayInts1000 values mismatch");
		}
		if (!Object.is(toArrayNegZeroEarly[5], -0) || !Object.is(toArrayNegZeroMid[20], -0) ||
			!Object.is(toArrayNegZeroAt128[128], -0) || !Object.is(fromGenNegZero[20], -0)) {
			throw new Error("-0 not preserved");
		}
		if (toArrayFloatAt16[16] !== 16.5 || toArrayFloatAt128[128] !== 128.5 || toArrayFloatAt150[150] !== 150.5) {
			throw new Error("float values mismatch");
		}
		if (toArrayMixedAt10[10] !== "x" || toArrayMixedAt150[150] !== "x" || fromGenMixedAt10[10] !== "x") {
			throw new Error("mixed values mismatch");
		}
		if (fromGenInts128.length !== 128 || fromGenInts1000.length !== 1000 || fromGenInts1000[999] !== 999) {
			throw new Error("fromGenInts values mismatch");
		}

		({
			toArrayInts128,
			toArrayInts1000,
			toArrayInts16,
			toArrayInts17,
			toArrayFloats17,
			toArrayFloats200,
			toArrayNegZeroEarly,
			toArrayNegZeroMid,
			toArrayNegZeroAt128,
			toArrayFloatAt16,
			toArrayFloatAt128,
			toArrayFloatAt150,
			toArrayStrings200,
			toArrayMixedAt10,
			toArrayMixedAt150,
			fromGenInts128,
			fromGenInts1000,
			fromGenInts16,
			fromGenFloats17,
			fromGenFloats200,
			fromGenNegZero,
			fromGenStrings200,
			fromGenMixedAt10,
		});
	`).Object()

	const (
		wantBoxed = iota
		wantNums
		wantInts
	)
	for _, tc := range []struct {
		name string
		want int
	}{
		{"toArrayInts128", wantInts},
		{"toArrayInts1000", wantInts},
		{"toArrayInts16", wantBoxed},
		{"toArrayInts17", wantNums},
		{"toArrayFloats17", wantNums},
		{"toArrayFloats200", wantNums},
		{"toArrayNegZeroEarly", wantNums},
		{"toArrayNegZeroMid", wantNums},
		{"toArrayNegZeroAt128", wantNums},
		{"toArrayFloatAt16", wantNums},
		{"toArrayFloatAt128", wantNums},
		{"toArrayFloatAt150", wantNums},
		{"toArrayStrings200", wantBoxed},
		{"toArrayMixedAt10", wantBoxed},
		{"toArrayMixedAt150", wantBoxed},
		{"fromGenInts128", wantInts},
		{"fromGenInts1000", wantInts},
		{"fromGenInts16", wantBoxed},
		{"fromGenFloats17", wantNums},
		{"fromGenFloats200", wantNums},
		{"fromGenNegZero", wantNums},
		{"fromGenStrings200", wantBoxed},
		{"fromGenMixedAt10", wantBoxed},
	} {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(tc.name)))).Object())
		})
		switch tc.want {
		case wantInts:
			if !raw.IsPackedInts() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedInts", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantNums:
			if !raw.IsPackedNums() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedNums", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantBoxed:
			if raw.IsPacked() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want boxed", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		}
	}
}

func BenchmarkArrayBuilderPromotion(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "IteratorToArrayInts1000",
			setup: `function* gen() { for (var i = 0; i < 1000; i++) yield i; }`,
			src:   `gen().toArray()`,
		},
		{
			name:  "IteratorToArrayFloats1000",
			setup: `function* gen() { for (var i = 0; i < 1000; i++) yield i + 0.5; }`,
			src:   `gen().toArray()`,
		},
		{
			name:  "IteratorToArrayStrings1000",
			setup: `var strs = []; for (var i = 0; i < 1000; i++) strs.push("s" + i); function* gen() { for (var i = 0; i < 1000; i++) yield strs[i]; }`,
			src:   `gen().toArray()`,
		},
		{
			name:  "ArrayFromGeneratorInts1000",
			setup: `function* gen() { for (var i = 0; i < 1000; i++) yield i; }`,
			src:   `Array.from(gen())`,
		},
		{
			name:  "ArrayFromGeneratorFloats1000",
			setup: `function* gen() { for (var i = 0; i < 1000; i++) yield i + 0.5; }`,
			src:   `Array.from(gen())`,
		},
		{
			name:  "ArrayFromGeneratorStrings1000",
			setup: `var strs = []; for (var i = 0; i < 1000; i++) strs.push("s" + i); function* gen() { for (var i = 0; i < 1000; i++) yield strs[i]; }`,
			src:   `Array.from(gen())`,
		},
		{
			name:  "ArrayFromGeneratorObjects1000",
			setup: `var objs = []; for (var i = 0; i < 1000; i++) objs.push({ a: i }); function* gen() { for (var i = 0; i < 1000; i++) yield objs[i]; }`,
			src:   `Array.from(gen())`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
			}
			s, err := cx.ParseScript(nil, "bench.js", wtf8.String(tc.src))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := s.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkArrayAndObjectOptimizations(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "ArraySortDense",
			setup: `var base = []; for (var i = 0; i < 256; i++) base.push((i * 73) % 256);`,
			src:   `base.slice().sort((a, b) => a - b)`,
		},
		{
			name:  "ArrayToSortedDense",
			setup: `var base = []; for (var i = 0; i < 256; i++) base.push((i * 73) % 256);`,
			src:   `base.toSorted((a, b) => a - b)`,
		},
		{
			name:  "ArrayToSortedDenseWithUndefined",
			setup: `var base = []; for (var i = 0; i < 256; i++) base.push(i % 8 === 0 ? undefined : (i * 73) % 256);`,
			src:   `base.toSorted((a, b) => a - b)`,
		},
		{
			name:  "IteratorToArrayInts",
			setup: `var base = []; for (var i = 0; i < 256; i++) base.push(i);`,
			src:   `base.values().toArray()`,
		},
		{
			name:  "IteratorToArrayMixed",
			setup: `var base = []; for (var i = 0; i < 256; i++) base.push(i % 2 === 0 ? i : "s" + i);`,
			src:   `base.values().toArray()`,
		},
		{
			name: "ObjectDefineProperties",
			setup: `var props = {};
				for (var i = 0; i < 32; i++) props["p" + i] = { value: i, enumerable: true, configurable: true, writable: true };`,
			src: `Object.defineProperties({}, props)`,
		},
		{
			name: "ObjectGetOwnPropertyNames",
			setup: `var obj = {};
				for (var i = 0; i < 64; i++) obj["p" + i] = i;`,
			src: `Object.getOwnPropertyNames(obj)`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			if tc.setup != "" {
				setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
				if err != nil {
					b.Fatal(err)
				}
				if _, _, err := setup.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
			s, err := cx.ParseScript(nil, "bench.js", wtf8.String(tc.src))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := s.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestArrayFlatAndFlatMap(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "flat.js", `
		function eq(a, b) {
			if (a.length !== b.length) return false;
			for (let i = 0; i < a.length; i++) {
				if ((i in a) !== (i in b)) return false;
				if (!Object.is(a[i], b[i])) return false;
			}
			return true;
		}
		function assertEq(name, a, b) {
			if (!eq(a, b)) {
				throw new Error(name + " mismatch: got " + JSON.stringify(a) + " want " + JSON.stringify(b));
			}
		}

		// flat: depth 1, packed ints (>= 128)
		const nestedInts = [];
		const wantInts = [];
		for (let i = 0; i < 64; i++) {
			nestedInts.push([i * 4, i * 4 + 1, i * 4 + 2, i * 4 + 3]);
			wantInts.push(i * 4, i * 4 + 1, i * 4 + 2, i * 4 + 3);
		}
		const flatInts = nestedInts.flat();
		assertEq("flatInts", flatInts, wantInts);

		// flat: depth 1, packed floats + -0 preservation
		const nestedFloats = [[-0, 0.5]];
		const wantFloats = [-0, 0.5];
		for (let i = 1; i < 32; i++) {
			nestedFloats.push([i + 0.25, i + 0.75]);
			wantFloats.push(i + 0.25, i + 0.75);
		}
		const flatFloats = nestedFloats.flat();
		assertEq("flatFloats", flatFloats, wantFloats);

		// flat: mixed values (boxed)
		const flatMixed = [1, ["a", 2], [true, null, undefined], { k: 3 }].flat();
		if (flatMixed.length !== 7 || flatMixed[0] !== 1 || flatMixed[1] !== "a" || flatMixed[2] !== 2 ||
			flatMixed[3] !== true || flatMixed[4] !== null || flatMixed[5] !== undefined || flatMixed[6].k !== 3) {
			throw new Error("flatMixed mismatch");
		}

		// flat: empty arrays
		assertEq("flatEmpty", [[], [], []].flat(), []);
		assertEq("flatZeroLen", [].flat(), []);

		// flat: nested depth, 0, negative, NaN, Infinity
		const deep = [1, [2, [3, [4]]]];
		assertEq("flatDepth0", deep.flat(0).map(x => Array.isArray(x) ? "arr" : x), [1, "arr"]);
		assertEq("flatDepthNeg", deep.flat(-5).map(x => Array.isArray(x) ? "arr" : x), [1, "arr"]);
		assertEq("flatDepthNaN", deep.flat(NaN).map(x => Array.isArray(x) ? "arr" : x), [1, "arr"]);
		assertEq("flatDepth2", deep.flat(2).map(x => Array.isArray(x) ? "arr" : x), [1, 2, 3, "arr"]);
		assertEq("flatDepth3", deep.flat(3), [1, 2, 3, 4]);
		assertEq("flatInfinity", deep.flat(Infinity), [1, 2, 3, 4]);

		// flat: deeply nested Infinity (>128 ints -> PackedInts)
		let deepChain = [];
		const wantDeepInts = [];
		for (let i = 0; i < 160; i++) {
			wantDeepInts.push(i);
		}
		for (let i = 159; i >= 0; i--) {
			deepChain = [i, deepChain];
		}
		const flatDeepInts = deepChain.flat(Infinity);
		assertEq("flatDeepInts", flatDeepInts, wantDeepInts);

		// flat: sparse arrays (outer holes and inner holes)
		const sparseOuter = new Array(100);
		sparseOuter[2] = [10, , 20];
		sparseOuter[50] = [, 30];
		sparseOuter[99] = 40;
		const flatSparse = sparseOuter.flat();
		assertEq("flatSparse", flatSparse, [10, 20, 30, 40]);

		// flat: depth valueOf mutates constructor before ArraySpeciesCreate
		let speciesCalled = 0;
		class CustomDepthSpecies extends Array {}
		const mutArr = [[1, 2], [3]];
		const depthObj = {
			valueOf() {
				mutArr.constructor = {
					[Symbol.species]: function (len) {
						speciesCalled++;
						return new CustomDepthSpecies(len);
					}
				};
				return 1;
			}
		};
		const mutRes = mutArr.flat(depthObj);
		if (speciesCalled !== 1 || !(mutRes instanceof CustomDepthSpecies)) {
			throw new Error("depth valueOf species mutation not observed");
		}
		assertEq("mutRes", Array.from(mutRes), [1, 2, 3]);

		// flatMap: packed ints (>= 128)
		const srcInts = [];
		for (let i = 0; i < 100; i++) srcInts.push(i);
		const flatMapInts = srcInts.flatMap(x => [x, x + 100]);
		const wantFMInts = [];
		for (let i = 0; i < 100; i++) wantFMInts.push(i, i + 100);
		assertEq("flatMapInts", flatMapInts, wantFMInts);

		// flatMap: packed floats + -0
		const srcFloats = [];
		for (let i = 0; i < 20; i++) srcFloats.push(i);
		const flatMapFloats = srcFloats.flatMap(x => x === 0 ? [-0, 0.5] : [x + 0.25, x + 0.75]);
		const wantFMFloats = [-0, 0.5];
		for (let i = 1; i < 20; i++) wantFMFloats.push(i + 0.25, i + 0.75);
		assertEq("flatMapFloats", flatMapFloats, wantFMFloats);

		// flatMap: boxed / mixed / non-array return values / nested arrays (only 1 level flattened)
		const arrayLikeVal = { 0: "a", 1: "b", length: 2 };
		const flatMapMixed = [1, 2, 3, 4].flatMap(x => {
			if (x === 1) return "str";
			if (x === 2) return [10, [20]];
			if (x === 3) return arrayLikeVal;
			return null;
		});
		if (flatMapMixed.length !== 5 || flatMapMixed[0] !== "str" || flatMapMixed[1] !== 10 ||
			!Array.isArray(flatMapMixed[2]) || flatMapMixed[2][0] !== 20 ||
			flatMapMixed[3] !== arrayLikeVal || flatMapMixed[4] !== null) {
			throw new Error("flatMapMixed mismatch");
		}

		// flatMap: sparse input, thisArg, callback arg order, sparse returned array
		const sparseFM = new Array(5);
		sparseFM[1] = 10;
		sparseFM[3] = 30;
		const fmCtx = { add: 5 };
		const fmSeen = [];
		const flatMapSparse = sparseFM.flatMap(function (v, i, self) {
			if (this !== fmCtx || self !== sparseFM) throw new Error("flatMap thisArg/self mismatch");
			fmSeen.push(i);
			const r = new Array(3);
			r[0] = v + this.add;
			r[2] = v + this.add + 1;
			return r;
		}, fmCtx);
		assertEq("fmSeen", fmSeen, [1, 3]);
		assertEq("flatMapSparse", flatMapSparse, [15, 16, 35, 36]);

		// flatMap: non-array scalar return values (packed ints)
		const flatMapScalar = srcInts.flatMap(x => x * 2);
		const wantFMScalar = srcInts.map(x => x * 2);
		assertEq("flatMapScalar", flatMapScalar, wantFMScalar);

		// flatMap: callback mutating constructor during iteration does not affect result
		const lateMut = [1, 2];
		const lateMutRes = lateMut.flatMap(x => {
			lateMut.constructor = { [Symbol.species]: CustomDepthSpecies };
			return [x, x * 10];
		});
		if (lateMutRes instanceof CustomDepthSpecies || !(lateMutRes instanceof Array)) {
			throw new Error("late constructor mutation affected flatMap result");
		}
		assertEq("lateMutRes", lateMutRes, [1, 10, 2, 20]);

		// Non-plain Symbol.species subclass
		let subSpeciesArgs = [];
		class SubArray extends Array {
			static get [Symbol.species]() {
				return function (...args) {
					subSpeciesArgs.push(args);
					return new SubArray(...args);
				};
			}
		}
		const sub = new SubArray([1, 2], [3, 4]);
		const subFlat = sub.flat();
		if (!(subFlat instanceof SubArray)) throw new Error("subFlat not SubArray");
		assertEq("subFlat", Array.from(subFlat), [1, 2, 3, 4]);
		const subFlatMap = sub.flatMap(x => x);
		if (!(subFlatMap instanceof SubArray)) throw new Error("subFlatMap not SubArray");
		assertEq("subFlatMap", Array.from(subFlatMap), [1, 2, 3, 4]);
		if (subSpeciesArgs.length !== 2 || subSpeciesArgs[0].length !== 1 || subSpeciesArgs[0][0] !== 0 ||
			subSpeciesArgs[1].length !== 1 || subSpeciesArgs[1][0] !== 0) {
			throw new Error("species constructor args mismatch");
		}

		// Array-like objects
		const arrayLike = { length: 4, 0: [1, 2], 2: 3, 3: [4, , 5] };
		assertEq("arrayLikeFlat", Array.prototype.flat.call(arrayLike), [1, 2, 3, 4, 5]);
		assertEq("arrayLikeFlatMap", Array.prototype.flatMap.call({ length: 4, 0: 10, 2: 20 }, (v, i) => [i, v]), [0, 10, 2, 20]);

		// Proxies: receiver, nested array, and revoked Proxy with depth 0 vs depth 1
		const proxyLog = [];
		const proxiedReceiver = new Proxy([[1, 2], [3]], {
			get(t, p, r) {
				proxyLog.push("get:" + String(p));
				return Reflect.get(t, p, r);
			},
			has(t, p) {
				proxyLog.push("has:" + String(p));
				return Reflect.has(t, p);
			}
		});
		assertEq("proxiedFlat", Array.prototype.flat.call(proxiedReceiver), [1, 2, 3]);
		if (proxyLog[0] !== "get:length" || !proxyLog.includes("has:0") || !proxyLog.includes("get:0")) {
			throw new Error("unexpected proxy trap order: " + proxyLog.join(","));
		}

		const proxiedInner = new Proxy([7, 8], {});
		assertEq("proxiedInnerFlat", [proxiedInner, 9].flat(), [7, 8, 9]);
		assertEq("proxiedInnerFlatMap", [1].flatMap(() => proxiedInner), [7, 8]);

		const rev = Proxy.revocable([1], {});
		rev.revoke();
		const depth0Rev = [rev.proxy].flat(0);
		if (depth0Rev.length !== 1 || depth0Rev[0] !== rev.proxy) {
			throw new Error("flat(0) should not inspect revoked Proxy");
		}
		let revokedThrew = false;
		try {
			[rev.proxy].flat(1);
		} catch (e) {
			revokedThrew = e instanceof TypeError;
		}
		if (!revokedThrew) {
			throw new Error("flat(1) should throw TypeError on revoked Proxy");
		}

		({
			flatInts,
			flatFloats,
			flatMixed,
			flatDeepInts,
			flatMapInts,
			flatMapFloats,
			flatMapMixed,
			flatMapScalar,
		});
	`).Object()

	const (
		wantBoxed = iota
		wantNums
		wantInts
	)
	for _, tc := range []struct {
		name string
		want int
	}{
		{"flatInts", wantInts},
		{"flatFloats", wantNums},
		{"flatMixed", wantBoxed},
		{"flatDeepInts", wantInts},
		{"flatMapInts", wantInts},
		{"flatMapFloats", wantNums},
		{"flatMapMixed", wantBoxed},
		{"flatMapScalar", wantNums}, // 100 ints: > packElemsThreshold (16) and < packedIntThreshold (128)
	} {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(tc.name)))).Object())
		})
		switch tc.want {
		case wantInts:
			if !raw.IsPackedInts() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedInts", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantNums:
			if !raw.IsPackedNums() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedNums", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantBoxed:
			if raw.IsPacked() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want boxed", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		}
	}
}

func BenchmarkArrayFlatAndFlatMap(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "FlatDepth1Ints1000",
			setup: `var arr = []; for (var i = 0; i < 250; i++) arr.push([i * 4, i * 4 + 1, i * 4 + 2, i * 4 + 3]);`,
			src:   `arr.flat()`,
		},
		{
			name:  "FlatDepth1Floats1000",
			setup: `var arr = []; for (var i = 0; i < 250; i++) arr.push([i + 0.1, i + 0.2, i + 0.3, i + 0.4]);`,
			src:   `arr.flat()`,
		},
		{
			name:  "FlatDepth1Mixed1000",
			setup: `var arr = []; for (var i = 0; i < 250; i++) arr.push([i, "s" + i, i + 1, "t" + i]);`,
			src:   `arr.flat()`,
		},
		{
			name:  "FlatNestedDepth2Ints1000",
			setup: `var arr = []; for (var i = 0; i < 125; i++) arr.push([[i * 8, i * 8 + 1, i * 8 + 2, i * 8 + 3], [i * 8 + 4, i * 8 + 5, i * 8 + 6, i * 8 + 7]]);`,
			src:   `arr.flat(2)`,
		},
		{
			name:  "FlatInfinityInts1000",
			setup: `var arr = []; for (var i = 0; i < 125; i++) arr.push([[i * 8, i * 8 + 1, i * 8 + 2, i * 8 + 3], [i * 8 + 4, i * 8 + 5, i * 8 + 6, i * 8 + 7]]);`,
			src:   `arr.flat(Infinity)`,
		},
		{
			name:  "FlatSparseInts400",
			setup: `var arr = new Array(1000); for (var i = 0; i < 1000; i += 10) arr[i] = [i, i + 1, i + 2, i + 3];`,
			src:   `arr.flat()`,
		},
		{
			name:  "FlatMapInts1000",
			setup: `var arr = []; for (var i = 0; i < 500; i++) arr.push(i);`,
			src:   `arr.flatMap(x => [x, x + 1])`,
		},
		{
			name:  "FlatMapFloats1000",
			setup: `var arr = []; for (var i = 0; i < 500; i++) arr.push(i + 0.5);`,
			src:   `arr.flatMap(x => [x, x + 0.25])`,
		},
		{
			name:  "FlatMapMixed1000",
			setup: `var arr = []; for (var i = 0; i < 500; i++) arr.push(i);`,
			src:   `arr.flatMap(x => [x, "s" + x])`,
		},
		{
			name:  "FlatMapScalar1000",
			setup: `var arr = []; for (var i = 0; i < 1000; i++) arr.push(i);`,
			src:   `arr.flatMap(x => x + 1)`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
			}
			s, err := cx.ParseScript(nil, "bench.js", wtf8.String(tc.src))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := s.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestArrayStorageOptimizationsAndKernels(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "array_opts.js", `
		// 1. unshift preserves PackedInts / PackedNums and handles edge cases.
		const unshiftInts = [];
		for (let i = 0; i < 200; i++) unshiftInts.push(i);
		if (unshiftInts.unshift(-2, -1) !== 202 || unshiftInts[0] !== -2 || unshiftInts[2] !== 0) {
			throw new Error("unshiftInts mismatch");
		}
		if (unshiftInts.unshift() !== 202) {
			throw new Error("unshiftInts empty mismatch");
		}

		const unshiftWiden = [];
		for (let i = 0; i < 200; i++) unshiftWiden.push(i);
		unshiftWiden.unshift(-0, 1.5);
		if (!Object.is(unshiftWiden[0], -0) || unshiftWiden[1] !== 1.5 || unshiftWiden[2] !== 0) {
			throw new Error("unshiftWiden mismatch");
		}

		const unshiftNums = [];
		for (let i = 0; i < 200; i++) unshiftNums.push(i + 0.5);
		unshiftNums.unshift(-0.5);
		if (unshiftNums.length !== 201 || unshiftNums[0] !== -0.5 || unshiftNums[1] !== 0.5) {
			throw new Error("unshiftNums mismatch");
		}

		const unshiftBoxed = [];
		for (let i = 0; i < 200; i++) unshiftBoxed.push(i);
		unshiftBoxed.unshift("x");
		if (unshiftBoxed.length !== 201 || unshiftBoxed[0] !== "x" || unshiftBoxed[1] !== 0) {
			throw new Error("unshiftBoxed mismatch");
		}

		// 2. concat preserves packed storage and does not unpack packed sources.
		const packedSrcInts = [];
		for (let i = 0; i < 200; i++) packedSrcInts.push(i);
		const packedSrcNums = [];
		for (let i = 0; i < 200; i++) packedSrcNums.push(i + 0.5);

		const boxedIntsHead = [];
		boxedIntsHead.push(10, 20);
		const concatBoxedPlusInts = boxedIntsHead.concat(packedSrcInts);
		if (concatBoxedPlusInts.length !== 202 || concatBoxedPlusInts[0] !== 10 || concatBoxedPlusInts[2] !== 0) {
			throw new Error("concatBoxedPlusInts mismatch");
		}
		const concatMixedPlusInts = ["a", "b"].concat(packedSrcInts);
		if (concatMixedPlusInts.length !== 202 || concatMixedPlusInts[0] !== "a" || concatMixedPlusInts[2] !== 0) {
			throw new Error("concatMixedPlusInts mismatch");
		}
		const boxedIntsTail = [];
		boxedIntsTail.push(1000, 1001);
		const concatIntsPlusBoxed = packedSrcInts.concat(boxedIntsTail);
		if (concatIntsPlusBoxed.length !== 202 || concatIntsPlusBoxed[200] !== 1000 || concatIntsPlusBoxed[201] !== 1001) {
			throw new Error("concatIntsPlusBoxed mismatch");
		}
		const concatNonSpreadable = packedSrcInts.concat(999, 1000);
		if (concatNonSpreadable.length !== 202 || concatNonSpreadable[200] !== 999 || concatNonSpreadable[201] !== 1000) {
			throw new Error("concatNonSpreadable mismatch");
		}
		const concatBoxedPlusNums = [1, 2].concat(packedSrcNums);
		if (concatBoxedPlusNums.length !== 202 || concatBoxedPlusNums[2] !== 0.5) {
			throw new Error("concatBoxedPlusNums mismatch");
		}

		// Custom Symbol.species returning a pre-populated array must still write at index 0.
		class PrePopulatedSpecies extends Array {
			static get [Symbol.species]() {
				return function () { return [99, 98, 97]; };
			}
		}
		const sp = new PrePopulatedSpecies(10, 20);
		const spRes = sp.concat(30);
		if (spRes.length !== 3 || spRes[0] !== 10 || spRes[1] !== 20 || spRes[2] !== 30) {
			throw new Error("PrePopulatedSpecies concat mismatch: " + spRes.join(","));
		}

		// 3. Spread and push keep PackedInts.
		const spreadInts = [1, 2, ...packedSrcInts];
		if (spreadInts.length !== 202 || spreadInts[0] !== 1 || spreadInts[2] !== 0) {
			throw new Error("spreadInts mismatch");
		}
		const spreadNegZero = [-0, ...packedSrcInts];
		if (!Object.is(spreadNegZero[0], -0) || spreadNegZero[1] !== 0) {
			throw new Error("spreadNegZero mismatch");
		}
		const pushInts = [];
		pushInts.push(1, 2);
		pushInts.push(...packedSrcInts);
		if (pushInts.length !== 202 || pushInts[2] !== 0) {
			throw new Error("pushInts mismatch");
		}

		// 4. Packed numeric join.
		const joinedInts = packedSrcInts.join(",");
		if (!joinedInts.startsWith("0,1,2,3,4,") || !joinedInts.endsWith(",198,199")) {
			throw new Error("joinedInts mismatch");
		}
		const joinedNums = packedSrcNums.join(":");
		if (!joinedNums.startsWith("0.5:1.5:2.5:") || !joinedNums.endsWith(":198.5:199.5")) {
			throw new Error("joinedNums mismatch");
		}
		const joinedNonASCII = packedSrcInts.slice(0, 3).join("・");
		if (joinedNonASCII !== "0・1・2") {
			throw new Error("joinedNonASCII mismatch");
		}

		// 5. Array.prototype.at kernel and edge cases.
		for (let i = 0; i < 10; i++) {
			if (packedSrcInts.at(0) !== 0 || packedSrcInts.at(-1) !== 199 || packedSrcInts.at(200) !== undefined || packedSrcInts.at(-201) !== undefined) {
				throw new Error("at packedInts mismatch");
			}
			if (packedSrcInts.at(undefined) !== 0 || packedSrcInts.at(NaN) !== 0 || packedSrcInts.at(1.9) !== 1 || packedSrcInts.at(-1.9) !== 199) {
				throw new Error("at coercion mismatch");
			}
			if (packedSrcInts.at(Infinity) !== undefined || packedSrcInts.at(-Infinity) !== undefined) {
				throw new Error("at infinity mismatch");
			}
			if (packedSrcInts.at("5") !== 5 || packedSrcInts.at({ valueOf() { return -2; } }) !== 198) {
				throw new Error("at non-number arg mismatch");
			}
		}
		const holeArr = [10, , 30];
		Array.prototype[1] = 20;
		try {
			if (holeArr.at(1) !== 20) {
				throw new Error("at hole proto mismatch");
			}
		} finally {
			delete Array.prototype[1];
		}
		const proxyAt = new Proxy([7, 8, 9], {
			get(t, p, r) { return p === "1" ? 88 : Reflect.get(t, p, r); }
		});
		if (proxyAt.at(1) !== 88) {
			throw new Error("at proxy mismatch");
		}

		// 6. Array.prototype.lastIndexOf kernel and edge cases.
		for (let i = 0; i < 10; i++) {
			if (packedSrcInts.lastIndexOf(199) !== 199 || packedSrcInts.lastIndexOf(0) !== 0 || packedSrcInts.lastIndexOf(-0) !== 0 || packedSrcInts.lastIndexOf(999) !== -1) {
				throw new Error("lastIndexOf packedInts mismatch");
			}
			if (packedSrcNums.lastIndexOf(199.5) !== 199 || packedSrcNums.lastIndexOf(NaN) !== -1) {
				throw new Error("lastIndexOf packedNums mismatch");
			}
			if ([].lastIndexOf(1) !== -1) {
				throw new Error("lastIndexOf empty mismatch");
			}
			if (["a", "b", "a"].lastIndexOf("a") !== 2 || ["a", "b", "a"].lastIndexOf("a", 1) !== 0) {
				throw new Error("lastIndexOf boxed mismatch");
			}
		}
		Array.prototype[1] = 20;
		try {
			if (holeArr.lastIndexOf(20) !== 1) {
				throw new Error("lastIndexOf hole proto mismatch");
			}
		} finally {
			delete Array.prototype[1];
		}

		// 7. Array.prototype.shift kernel and edge cases.
		const shiftEmpty = [];
		if (shiftEmpty.shift() !== undefined || shiftEmpty.length !== 0) {
			throw new Error("shift empty mismatch");
		}
		const shiftInts = packedSrcInts.slice();
		for (let i = 0; i < 200; i++) {
			if (shiftInts.shift() !== i) {
				throw new Error("shiftInts mismatch at " + i);
			}
		}
		if (shiftInts.shift() !== undefined || shiftInts.length !== 0) {
			throw new Error("shiftInts end mismatch");
		}
		// SharedElems literal in a loop must not corrupt the constant template.
		for (let i = 0; i < 5; i++) {
			const lit = [10, 20, 30];
			if (lit.shift() !== 10 || lit.length !== 2 || lit[0] !== 20) {
				throw new Error("shift shared literal mismatch");
			}
		}
		// Hole at index 0 with prototype element.
		Array.prototype[0] = 77;
		try {
			const h = [, 2];
			if (h.shift() !== 77 || h.length !== 1 || h[0] !== 2) {
				throw new Error("shift hole proto mismatch");
			}
		} finally {
			delete Array.prototype[0];
		}

		({
			unshiftInts,
			unshiftWiden,
			unshiftNums,
			unshiftBoxed,
			packedSrcInts,
			packedSrcNums,
			concatBoxedPlusInts,
			concatMixedPlusInts,
			concatIntsPlusBoxed,
			concatNonSpreadable,
			concatBoxedPlusNums,
			spreadInts,
			spreadNegZero,
			pushInts,
		});
	`).Object()

	const (
		wantInts = iota
		wantNums
		wantBoxed
	)
	for _, tc := range []struct {
		name string
		want int
	}{
		{"unshiftInts", wantInts},
		{"unshiftWiden", wantNums},
		{"unshiftNums", wantNums},
		{"unshiftBoxed", wantBoxed},
		{"packedSrcInts", wantInts},
		{"packedSrcNums", wantNums},
		{"concatBoxedPlusInts", wantInts},
		{"concatMixedPlusInts", wantBoxed},
		{"concatIntsPlusBoxed", wantInts},
		{"concatNonSpreadable", wantInts},
		{"concatBoxedPlusNums", wantNums},
		{"spreadInts", wantInts},
		{"spreadNegZero", wantNums},
		{"pushInts", wantInts},
	} {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(tc.name)))).Object())
		})
		switch tc.want {
		case wantInts:
			if !raw.IsPackedInts() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedInts", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantNums:
			if !raw.IsPackedNums() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedNums", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantBoxed:
			if raw.IsPacked() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want boxed", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		}
	}
}

func BenchmarkArrayStorageOptimizations(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "UnshiftPackedInts200",
			setup: `var base = []; for (var i = 0; i < 200; i++) base.push(i);`,
			src:   `var a = base.slice(); a.unshift(1, 2, 3, 4);`,
		},
		{
			name:  "ConcatBoxedPlusPackedInts200",
			setup: `var src = []; for (var i = 0; i < 200; i++) src.push(i); var head = [1, 2, 3];`,
			src:   `head.concat(src)`,
		},
		{
			name:  "ConcatMixedPlusPackedInts200",
			setup: `var src = []; for (var i = 0; i < 200; i++) src.push(i); var head = ["a", "b"];`,
			src:   `head.concat(src)`,
		},
		{
			name:  "ConcatScalars",
			setup: `var src = []; for (var i = 0; i < 200; i++) src.push(i);`,
			src:   `src.concat(1, 2, 3, 4, 5, 6, 7, 8)`,
		},
		{
			name:  "JoinPackedInts1000",
			setup: `var arr = []; for (var i = 0; i < 1000; i++) arr.push(i);`,
			src:   `arr.join(",")`,
		},
		{
			name:  "JoinPackedNums1000",
			setup: `var arr = []; for (var i = 0; i < 1000; i++) arr.push(i + 0.5);`,
			src:   `arr.join(",")`,
		},
		{
			name:  "ArrayAtLoop",
			setup: `var arr = []; for (var i = 0; i < 200; i++) arr.push(i);`,
			src:   `var s = 0; for (var i = 0; i < 200; i++) s += arr.at(-1) + arr.at(i);`,
		},
		{
			name:  "ArrayLastIndexOfLoop",
			setup: `var arr = []; for (var i = 0; i < 200; i++) arr.push(i);`,
			src:   `var s = 0; for (var i = 0; i < 50; i++) s += arr.lastIndexOf(i);`,
		},
		{
			name:  "ArrayShiftDrain200",
			setup: `var base = []; for (var i = 0; i < 200; i++) base.push(i);`,
			src:   `var a = base.slice(); while (a.length > 0) a.shift();`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
			}
			s, err := cx.ParseScript(nil, "bench.js", wtf8.String(tc.src))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := s.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestArrayBuiltinOptimizations(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "array_builtin_opt.js", `
		// 1. Array.prototype.sort dense read & write-back fast paths.
		const sortInts = [];
		for (let i = 199; i >= 0; i--) sortInts.push(i);
		sortInts.sort((a, b) => a - b);
		for (let i = 0; i < 200; i++) {
			if (sortInts[i] !== i) throw new Error("sortInts mismatch at " + i);
		}

		const sortNums = [];
		for (let i = 199; i >= 0; i--) sortNums.push(i + 0.5);
		sortNums.sort((a, b) => a - b);
		for (let i = 0; i < 200; i++) {
			if (sortNums[i] !== i + 0.5) throw new Error("sortNums mismatch at " + i);
		}

		// SharedElems constant literal sort in a loop must not corrupt the template.
		for (let i = 0; i < 5; i++) {
			const lit = [3, 1, 2];
			lit.sort((a, b) => a - b);
			if (lit[0] !== 1 || lit[1] !== 2 || lit[2] !== 3) {
				throw new Error("sort shared literal mismatch");
			}
		}

		// Dense boxed array with undefineds (must keep trailing undefineds, not holes).
		const sortUndef = [undefined, "b", undefined, "a", "c"];
		sortUndef.sort();
		if (sortUndef.length !== 5 || sortUndef[0] !== "a" || sortUndef[1] !== "b" || sortUndef[2] !== "c" ||
			sortUndef[3] !== undefined || !(3 in sortUndef) || sortUndef[4] !== undefined || !(4 in sortUndef)) {
			throw new Error("sortUndef mismatch");
		}

		// Comparator mutating array mid-sort (pushing extra element).
		const sortPush = [3, 1, 2];
		let pushed = false;
		sortPush.sort((a, b) => {
			if (!pushed) {
				pushed = true;
				sortPush.push(99);
			}
			return a - b;
		});
		if (sortPush.length !== 4 || sortPush[0] !== 1 || sortPush[1] !== 2 || sortPush[2] !== 3 || sortPush[3] !== 99) {
			throw new Error("sortPush mismatch: " + sortPush.join(","));
		}

		// Comparator mutating array mid-sort (deleting an element -> hole).
		const sortDel = [3, 1, 2];
		let deleted = false;
		sortDel.sort((a, b) => {
			if (!deleted) {
				deleted = true;
				delete sortDel[1];
			}
			return a - b;
		});
		if (sortDel.length !== 3 || sortDel[0] !== 1 || sortDel[1] !== 2 || sortDel[2] !== 3 || !(1 in sortDel)) {
			throw new Error("sortDel mismatch");
		}

		// Comparator shrinking array mid-sort.
		const sortShrink = [3, 1, 2];
		let shrunk = false;
		sortShrink.sort((a, b) => {
			if (!shrunk) {
				shrunk = true;
				sortShrink.length = 1;
			}
			return a - b;
		});
		if (sortShrink.length !== 3 || sortShrink[0] !== 1 || sortShrink[1] !== 2 || sortShrink[2] !== 3) {
			throw new Error("sortShrink mismatch");
		}

		// Sparse array sort must delete trailing holes.
		const sortSparse = [3, , 1, undefined, , 2];
		sortSparse.sort((a, b) => a - b);
		if (sortSparse.length !== 6 || sortSparse[0] !== 1 || sortSparse[1] !== 2 || sortSparse[2] !== 3 ||
			sortSparse[3] !== undefined || !(3 in sortSparse) || (4 in sortSparse) || (5 in sortSparse)) {
			throw new Error("sortSparse mismatch");
		}

		// 2. Array(...) and Array.of(...).
		const ctorSmall = Array(1, 2, 3, 4);
		if (ctorSmall.length !== 4 || ctorSmall[0] !== 1 || ctorSmall[3] !== 4) {
			throw new Error("ctorSmall mismatch");
		}
		const ofSmall = Array.of("a", "b", "c");
		if (ofSmall.length !== 3 || ofSmall[0] !== "a" || ofSmall[2] !== "c") {
			throw new Error("ofSmall mismatch");
		}
		const ofEmpty = Array.of();
		if (ofEmpty.length !== 0) {
			throw new Error("ofEmpty mismatch");
		}
		const ctorInts = Array(...sortInts);
		const ofInts = Array.of(...sortInts);
		const ofNums = Array.of(...sortNums);
		const ofMixed = Array.of(...sortInts, "tail");
		if (ctorInts.length !== 200 || ctorInts[199] !== 199 || ofInts.length !== 200 || ofNums[199] !== 199.5 || ofMixed[200] !== "tail") {
			throw new Error("Array/Array.of long mismatch");
		}
		class SubArray extends Array {}
		const subCtor = new SubArray(10, 20, 30);
		const subOf = SubArray.of(10, 20, 30);
		if (!(subCtor instanceof SubArray) || subCtor.length !== 3 || !(subOf instanceof SubArray) || subOf[2] !== 30) {
			throw new Error("SubArray mismatch");
		}

		// 3. Array.prototype.slice on non-Array objects (arguments, TypedArray, sparse array-like, Proxy).
		function sliceArgs() {
			return Array.prototype.slice.call(arguments, 1, -1);
		}
		const slicedArgsSmall = sliceArgs(10, 20, 30, 40, 50);
		if (!Array.isArray(slicedArgsSmall) || slicedArgsSmall.length !== 3 || slicedArgsSmall[0] !== 20 || slicedArgsSmall[2] !== 40) {
			throw new Error("slicedArgsSmall mismatch");
		}
		const slicedArgsEmpty = sliceArgs(10);
		if (!Array.isArray(slicedArgsEmpty) || slicedArgsEmpty.length !== 0) {
			throw new Error("slicedArgsEmpty mismatch");
		}

		const taSmall = new Int32Array([10, 20, 30, 40]);
		const slicedTaSmall = Array.prototype.slice.call(taSmall, 1, 3);
		if (!Array.isArray(slicedTaSmall) || slicedTaSmall.length !== 2 || slicedTaSmall[0] !== 20 || slicedTaSmall[1] !== 30) {
			throw new Error("slicedTaSmall mismatch");
		}

		const taLarge = new Int32Array(200);
		for (let i = 0; i < 200; i++) taLarge[i] = i;
		const slicedTaLarge = Array.prototype.slice.call(taLarge);
		if (!Array.isArray(slicedTaLarge) || slicedTaLarge.length !== 200 || slicedTaLarge[0] !== 0 || slicedTaLarge[199] !== 199) {
			throw new Error("slicedTaLarge mismatch");
		}

		// Sparse array-like (small and large) must preserve holes.
		const sparseLikeSmall = { length: 6, 0: "a", 1: "b", 4: "e" };
		const slicedSparseSmall = Array.prototype.slice.call(sparseLikeSmall);
		if (slicedSparseSmall.length !== 6 || slicedSparseSmall[0] !== "a" || slicedSparseSmall[1] !== "b" ||
			(2 in slicedSparseSmall) || (3 in slicedSparseSmall) || slicedSparseSmall[4] !== "e" || (5 in slicedSparseSmall)) {
			throw new Error("slicedSparseSmall mismatch");
		}

		const sparseLikeLarge = { length: 100, 0: 1, 1: 2, 50: 51, 99: 100 };
		const slicedSparseLarge = Array.prototype.slice.call(sparseLikeLarge);
		if (slicedSparseLarge.length !== 100 || slicedSparseLarge[0] !== 1 || slicedSparseLarge[1] !== 2 ||
			(2 in slicedSparseLarge) || (49 in slicedSparseLarge) || slicedSparseLarge[50] !== 51 || slicedSparseLarge[99] !== 100) {
			throw new Error("slicedSparseLarge mismatch");
		}

		const sparseLikeHoleAt0 = { length: 50, 25: "mid" };
		const slicedHoleAt0 = Array.prototype.slice.call(sparseLikeHoleAt0);
		if (slicedHoleAt0.length !== 50 || (0 in slicedHoleAt0) || slicedHoleAt0[25] !== "mid" || (49 in slicedHoleAt0)) {
			throw new Error("slicedHoleAt0 mismatch");
		}

		// Proxy must still invoke has/get traps and respect Symbol.species if proxying an Array.
		const proxyLog = [];
		const proxyTarget = [10, 20, 30];
		const proxySlice = Array.prototype.slice.call(new Proxy(proxyTarget, {
			has(t, p) { proxyLog.push("has:" + String(p)); return p in t; },
			get(t, p, r) { proxyLog.push("get:" + String(p)); return Reflect.get(t, p, r); },
		}), 0, 2);
		if (proxySlice.length !== 2 || proxySlice[0] !== 10 || proxySlice[1] !== 20 || !proxyLog.includes("has:0")) {
			throw new Error("proxySlice mismatch: " + proxyLog.join(","));
		}

		// 4. toReversed, toSpliced, with on TypedArray and array-likes.
		const toRevTaSmall = Array.prototype.toReversed.call(taSmall);
		if (toRevTaSmall.join(",") !== "40,30,20,10") {
			throw new Error("toRevTaSmall mismatch");
		}
		const toRevTaLarge = Array.prototype.toReversed.call(taLarge);
		if (toRevTaLarge.length !== 200 || toRevTaLarge[0] !== 199 || toRevTaLarge[199] !== 0) {
			throw new Error("toRevTaLarge mismatch");
		}
		const toRevSparse = Array.prototype.toReversed.call({ length: 4, 0: "a", 3: "d" });
		if (toRevSparse.length !== 4 || toRevSparse[0] !== "d" || !(1 in toRevSparse) || toRevSparse[1] !== undefined || toRevSparse[3] !== "a") {
			throw new Error("toRevSparse mismatch");
		}

		const toSplTaSmall = Array.prototype.toSpliced.call(taSmall, 1, 2, 99, 98, 97);
		if (toSplTaSmall.join(",") !== "10,99,98,97,40") {
			throw new Error("toSplTaSmall mismatch");
		}
		const toSplTaLarge = Array.prototype.toSpliced.call(taLarge, 100, 2, 999, 998);
		if (toSplTaLarge.length !== 200 || toSplTaLarge[99] !== 99 || toSplTaLarge[100] !== 999 || toSplTaLarge[101] !== 998 || toSplTaLarge[102] !== 102) {
			throw new Error("toSplTaLarge mismatch");
		}

		const withTaSmall = Array.prototype.with.call(taSmall, 2, 77);
		if (withTaSmall.join(",") !== "10,20,77,40") {
			throw new Error("withTaSmall mismatch");
		}
		const withTaLarge = Array.prototype.with.call(taLarge, 100, 777);
		if (withTaLarge.length !== 200 || withTaLarge[100] !== 777 || withTaLarge[99] !== 99) {
			throw new Error("withTaLarge mismatch");
		}

		let rangeErrCount = 0;
		try { Array.prototype.toReversed.call({ length: 4294967296 }); } catch (e) { if (e instanceof RangeError) rangeErrCount++; }
		try { Array.prototype.with.call({ length: 4294967296 }, 0, 1); } catch (e) { if (e instanceof RangeError) rangeErrCount++; }
		try { Array.prototype.slice.call({ length: 4294967296 }); } catch (e) { if (e instanceof RangeError) rangeErrCount++; }
		if (rangeErrCount !== 3) {
			throw new Error("expected 3 RangeErrors, got " + rangeErrCount);
		}

		// 5. Object.groupBy and Map.groupBy (small <= 4 and larger > 4 groups).
		const items = [];
		for (let i = 0; i < 30; i++) items.push(i);
		const objGrouped = Object.groupBy(items, x => "k" + (x % 10));
		if (Object.getPrototypeOf(objGrouped) !== null || Object.keys(objGrouped).length !== 10) {
			throw new Error("objGrouped shape mismatch");
		}
		if (objGrouped.k0.join(",") !== "0,10,20" || objGrouped.k9.join(",") !== "9,19,29") {
			throw new Error("objGrouped values mismatch");
		}
		const objGroupedLarge = Object.groupBy(items, x => x % 2 === 0 ? "even" : "odd");
		if (objGroupedLarge.even.length !== 15 || objGroupedLarge.odd.length !== 15 || objGroupedLarge.even[14] !== 28) {
			throw new Error("objGroupedLarge mismatch");
		}

		const mapGrouped = Map.groupBy(items, x => x % 10);
		if (mapGrouped.size !== 10 || mapGrouped.get(0).join(",") !== "0,10,20" || mapGrouped.get(9).join(",") !== "9,19,29") {
			throw new Error("mapGrouped mismatch");
		}
		const mapGroupedLarge = Map.groupBy(items, x => x % 2);
		if (mapGroupedLarge.get(0).length !== 15 || mapGroupedLarge.get(1).length !== 15) {
			throw new Error("mapGroupedLarge mismatch");
		}

		({
			sortInts,
			sortNums,
			ctorInts,
			ofInts,
			ofNums,
			ofMixed,
			slicedTaLarge,
			toRevTaLarge,
			toSplTaLarge,
			withTaLarge,
		});
	`).Object()

	const (
		wantInts = iota
		wantNums
		wantBoxed
	)
	for _, tc := range []struct {
		name string
		want int
	}{
		{"sortInts", wantInts},
		{"sortNums", wantNums},
		{"ctorInts", wantInts},
		{"ofInts", wantInts},
		{"ofNums", wantNums},
		{"ofMixed", wantBoxed},
		{"slicedTaLarge", wantInts},
		{"toRevTaLarge", wantInts},
		{"toSplTaLarge", wantInts},
		{"withTaLarge", wantInts},
	} {
		var raw arrayPacking
		cx.Run(func() {
			raw = arrayPackingOf(cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(tc.name)))).Object())
		})
		switch tc.want {
		case wantInts:
			if !raw.IsPackedInts() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedInts", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantNums:
			if !raw.IsPackedNums() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want PackedNums", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		case wantBoxed:
			if raw.IsPacked() {
				t.Errorf("%s: PackedInts=%t PackedNums=%t, want boxed", tc.name, raw.IsPackedInts(), raw.IsPackedNums())
			}
		}
	}
}

func BenchmarkArrayBuiltinOptimizations(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "SortPackedInts200",
			setup: `var base = []; for (var i = 0; i < 200; i++) base.push((i * 73) % 200);`,
			src:   `var a = base.slice(); a.sort(function(x, y) { return x - y; });`,
		},
		{
			name:  "SortPackedNums200",
			setup: `var base = []; for (var i = 0; i < 200; i++) base.push(((i * 73) % 200) + 0.5);`,
			src:   `var a = base.slice(); a.sort(function(x, y) { return x - y; });`,
		},
		{
			name:  "SortBoxedStrings100",
			setup: `var base = []; for (var i = 0; i < 100; i++) base.push("s" + ((i * 37) % 100));`,
			src:   `var a = base.slice(); a.sort();`,
		},
		{
			name:  "ArrayCtorSmall4",
			setup: ``,
			src:   `for (var i = 0; i < 100; i++) Array(1, 2, 3, 4);`,
		},
		{
			name:  "ArrayOfSmall4",
			setup: ``,
			src:   `for (var i = 0; i < 100; i++) Array.of(1, 2, 3, 4);`,
		},
		{
			name:  "ArrayOfInts200",
			setup: `var base = []; for (var i = 0; i < 200; i++) base.push(i);`,
			src:   `Array.of.apply(Array, base);`,
		},
		{
			name:  "SliceArgumentsSmall",
			setup: `function f() { return Array.prototype.slice.call(arguments); }`,
			src:   `for (var i = 0; i < 100; i++) f(1, 2, 3, 4);`,
		},
		{
			name:  "SliceTypedArray200",
			setup: `var ta = new Int32Array(200); for (var i = 0; i < 200; i++) ta[i] = i;`,
			src:   `Array.prototype.slice.call(ta);`,
		},
		{
			name:  "ToReversedTypedArray200",
			setup: `var ta = new Int32Array(200); for (var i = 0; i < 200; i++) ta[i] = i;`,
			src:   `Array.prototype.toReversed.call(ta);`,
		},
		{
			name:  "ToSplicedTypedArray200",
			setup: `var ta = new Int32Array(200); for (var i = 0; i < 200; i++) ta[i] = i;`,
			src:   `Array.prototype.toSpliced.call(ta, 100, 2, 999, 998);`,
		},
		{
			name:  "WithTypedArray200",
			setup: `var ta = new Int32Array(200); for (var i = 0; i < 200; i++) ta[i] = i;`,
			src:   `Array.prototype.with.call(ta, 100, 999);`,
		},
		{
			name:  "ObjectGroupBySmallGroups",
			setup: `var items = []; for (var i = 0; i < 150; i++) items.push(i);`,
			src:   `Object.groupBy(items, function(x) { return x % 50; });`,
		},
		{
			name:  "MapGroupBySmallGroups",
			setup: `var items = []; for (var i = 0; i < 150; i++) items.push(i);`,
			src:   `Map.groupBy(items, function(x) { return x % 50; });`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
			}
			s, err := cx.ParseScript(nil, "bench.js", wtf8.String(tc.src))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := s.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestApplyPreservesPackedArrays(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	fixtures := evalBuiltinScript(t, cx, "apply_packed.js", `
		"use strict";
		const packedInts = [];
		for (let i = 0; i < 200; i++) packedInts.push(i);
		const packedNums = [];
		for (let i = 0; i < 200; i++) packedNums.push(i + 0.5);

		function sum() {
			let s = 0;
			for (let i = 0; i < arguments.length; i++) s += arguments[i];
			return s;
		}
		function tailApply(fn, arr) {
			return fn.apply(null, arr);
		}
		function tailReflectApply(fn, arr) {
			return Reflect.apply(fn, null, arr);
		}

		const wantInts = 199 * 200 / 2;
		const wantNums = wantInts + 200 * 0.5;
		if (sum.apply(null, packedInts) !== wantInts) throw new Error("apply packedInts");
		if (Reflect.apply(sum, null, packedInts) !== wantInts) throw new Error("Reflect.apply packedInts");
		if (tailApply(sum, packedInts) !== wantInts) throw new Error("tail apply packedInts");
		if (tailReflectApply(sum, packedInts) !== wantInts) throw new Error("tail Reflect.apply packedInts");
		if (Math.max.apply(null, packedInts) !== 199) throw new Error("native apply packedInts");

		if (sum.apply(null, packedNums) !== wantNums) throw new Error("apply packedNums");
		if (Reflect.apply(sum, null, packedNums) !== wantNums) throw new Error("Reflect.apply packedNums");
		if (tailApply(sum, packedNums) !== wantNums) throw new Error("tail apply packedNums");
		if (tailReflectApply(sum, packedNums) !== wantNums) throw new Error("tail Reflect.apply packedNums");

		const boundSum = sum.bind(null, 1000);
		if (boundSum.apply(null, packedInts) !== wantInts + 1000) throw new Error("bound apply packedInts");

		({ packedInts, packedNums });
	`).Object()

	getFixture := func(name string) *value.Object {
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(fixtures, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getFixture("packedInts")).IsPackedInts() {
		t.Error("packedInts was unpacked by apply / Reflect.apply")
	}
	if !arrayPackingOf(getFixture("packedNums")).IsPackedNums() {
		t.Error("packedNums was unpacked by apply / Reflect.apply")
	}
}

func TestArrayFromDenseFastPath(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "array_from.js", `
		const packedInts = [];
		for (let i = 0; i < 200; i++) packedInts.push(i);
		const packedNums = [];
		for (let i = 0; i < 200; i++) packedNums.push(i + 0.25);

		const copyInts = Array.from(packedInts);
		const copyNums = Array.from(packedNums);
		if (copyInts === packedInts || copyInts.length !== 200 || copyInts[199] !== 199) throw new Error("copyInts");
		if (copyNums === packedNums || copyNums.length !== 200 || copyNums[199] !== 199.25) throw new Error("copyNums");
		copyInts[0] = 999;
		if (packedInts[0] !== 0) throw new Error("mutated source");

		const empty = Array.from([]);
		if (empty.length !== 0) throw new Error("empty");

		const shortDense = Array.from(["a", "b", "c"]);
		if (shortDense.join(",") !== "a,b,c") throw new Error("shortDense");

		// Holey array falls back to iterator (holes become undefined).
		const holey = [1, , 3];
		const fromHoley = Array.from(holey);
		if (fromHoley.length !== 3 || !(1 in fromHoley) || fromHoley[1] !== undefined) throw new Error("holey");

		// Subclassed array and custom constructor.
		class Sub extends Array {}
		const sub = new Sub(1, 2, 3);
		const fromSub = Array.from(sub);
		if (fromSub instanceof Sub || fromSub.join(",") !== "1,2,3") throw new Error("fromSub");
		const subFrom = Sub.from(packedInts);
		if (!(subFrom instanceof Sub) || subFrom.length !== 200) throw new Error("Sub.from");

		// mapFn bypasses bulk copy.
		const mapped = Array.from(packedInts, x => x * 2);
		if (mapped.length !== 200 || mapped[10] !== 20) throw new Error("mapped");

		// Modified iterator protocol bypasses bulk copy.
		const origNext = Object.getPrototypeOf([][Symbol.iterator]()).next;
		let nextCalls = 0;
		Object.getPrototypeOf([][Symbol.iterator]()).next = function() {
			nextCalls++;
			return origNext.call(this);
		};
		try {
			const viaCustomNext = Array.from([10, 20]);
			if (viaCustomNext.join(",") !== "10,20" || nextCalls !== 3) throw new Error("custom next");
		} finally {
			Object.getPrototypeOf([][Symbol.iterator]()).next = origNext;
		}

		({ copyInts, copyNums });
	`).Object()

	getRes := func(name string) *value.Object {
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getRes("copyInts")).IsPackedInts() {
		t.Error("Array.from(packedInts) did not preserve PackedInts")
	}
	if !arrayPackingOf(getRes("copyNums")).IsPackedNums() {
		t.Error("Array.from(packedNums) did not preserve PackedNums")
	}
}

func TestArrayFlatAndFlatMapBulkAppend(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "flat_bulk.js", `
		const pInts1 = [];
		const pInts2 = [];
		for (let i = 0; i < 150; i++) {
			pInts1.push(i);
			pInts2.push(i + 150);
		}
		const pNums = [];
		for (let i = 0; i < 150; i++) pNums.push(i + 0.5);

		const flatInts = [pInts1, pInts2].flat();
		if (flatInts.length !== 300 || flatInts[0] !== 0 || flatInts[299] !== 299) throw new Error("flatInts");

		const flatMixedNum = [pInts1, pNums].flat();
		if (flatMixedNum.length !== 300 || flatMixedNum[149] !== 149 || flatMixedNum[150] !== 0.5) throw new Error("flatMixedNum");

		const flatMixedObj = [pInts1, ["x", "y"]].flat();
		if (flatMixedObj.length !== 152 || flatMixedObj[150] !== "x" || flatMixedObj[151] !== "y") throw new Error("flatMixedObj");

		// flat(0) and flat(-1) keep nested arrays unflattened while copying leaf elements.
		const flatZero = pInts1.flat(0);
		if (flatZero.length !== 150 || flatZero[149] !== 149) throw new Error("flatZero");

		// Holey inner arrays must skip holes.
		const flatHoley = [[1, , 3], [4, 5]].flat();
		if (flatHoley.length !== 4 || flatHoley.join(",") !== "1,3,4,5") throw new Error("flatHoley");

		// flatMap bulk-appends returned dense arrays.
		const fmInts = [0, 1].flatMap(k => k === 0 ? pInts1 : pInts2);
		if (fmInts.length !== 300 || fmInts[0] !== 0 || fmInts[299] !== 299) throw new Error("fmInts");

		// Species override still uses custom constructor.
		class SpeciesArray extends Array {
			static get [Symbol.species]() { return SpeciesArray; }
		}
		const sp = new SpeciesArray([1, 2], [3, 4]);
		const spFlat = sp.flat();
		if (!(spFlat instanceof SpeciesArray) || spFlat.join(",") !== "1,2,3,4") throw new Error("species flat");

		({ flatInts, flatMixedNum, fmInts });
	`).Object()

	getRes := func(name string) *value.Object {
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getRes("flatInts")).IsPackedInts() {
		t.Error("flatInts is not PackedInts")
	}
	if !arrayPackingOf(getRes("flatMixedNum")).IsPackedNums() {
		t.Error("flatMixedNum is not PackedNums")
	}
	if !arrayPackingOf(getRes("fmInts")).IsPackedInts() {
		t.Error("fmInts is not PackedInts")
	}
}

func TestJSONStringifyPackedArrays(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	res := evalBuiltinScript(t, cx, "json_packed.js", `
		const packedInts = [];
		for (let i = -50; i < 150; i++) packedInts.push(i);
		const sInts = JSON.stringify(packedInts);
		if (sInts !== "[" + packedInts.join(",") + "]") throw new Error("sInts mismatch");

		const packedNums = [];
		for (let i = 0; i < 100; i++) packedNums.push(i + 0.5);
		packedNums.push(-0, NaN, Infinity, -Infinity);
		const sNums = JSON.stringify(packedNums);
		if (!sNums.endsWith(",0,null,null,null]")) throw new Error("sNums special: " + sNums.slice(-30));

		// With replacer and space, falls back to standard formatting.
		const sSpace = JSON.stringify(packedInts.slice(0, 3), null, 2);
		if (sSpace !== "[\n  -50,\n  -49,\n  -48\n]") throw new Error("sSpace: " + sSpace);
		const sRepl = JSON.stringify(packedInts, (k, v) => k === "0" ? 9999 : v);
		if (!sRepl.startsWith("[9999,-49,")) throw new Error("sRepl: " + sRepl.slice(0, 20));

		// Extended length (trailing holes) must emit null.
		const extended = packedInts.slice();
		extended.length += 2;
		const sExt = JSON.stringify(extended);
		if (!sExt.endsWith(",149,null,null]")) throw new Error("sExt: " + sExt.slice(-20));

		({ packedInts, packedNums });
	`).Object()

	getRes := func(name string) *value.Object {
		var o *value.Object
		cx.Run(func() {
			o = cx.Get(res, value.NamedKey(cx.Intern(wtf8.String(name)))).Object()
		})
		return o
	}
	if !arrayPackingOf(getRes("packedInts")).IsPackedInts() {
		t.Error("packedInts was unpacked by JSON.stringify")
	}
	if !arrayPackingOf(getRes("packedNums")).IsPackedNums() {
		t.Error("packedNums was unpacked by JSON.stringify")
	}
}

type arrayPacking struct {
	packed, ints, nums bool
}

func (a arrayPacking) IsPacked() bool     { return a.packed }
func (a arrayPacking) IsPackedInts() bool { return a.ints }
func (a arrayPacking) IsPackedNums() bool { return a.nums }

func arrayPackingOf(o *value.Object) arrayPacking {
	p, pi, pn := engine.ArrayPacking(o)
	return arrayPacking{packed: p, ints: pi, nums: pn}
}
