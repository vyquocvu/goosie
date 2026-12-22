// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"errors"
	"testing"

	"github.com/hajimehoshi/ekuma"
)

// TestSmallValueSliceLimitAndPollBudget lowers MaxValueSliceLen on 64-bit hosts to exercise
// 32-bit/Wasm slice limits and MeasureVMPoll budget exhaustion across Array, TypedArray,
// ArrayBuffer, Map/Set, JSON, RegExp, and Iterator operations.
func TestSmallValueSliceLimitAndPollBudget(t *testing.T) {
	const limit = 2048
	prev := ekuma.SetMaxValueSliceLenForTest(limit)
	defer ekuma.SetMaxValueSliceLenForTest(prev)

	ctx := t.Context()

	// Helper JS snippet allowing either clean success or clean JS RangeError.
	const prelude = `
		function allowSuccessOrRangeError(label, fn) {
			try {
				fn();
			} catch (e) {
				if (e instanceof RangeError) return;
				throw new Error(label + ": unexpected error " + e);
			}
		}
		function makeClosingIter(n, makeVal) {
			let i = 0;
			const state = { closed: false };
			const it = {
				[Symbol.iterator]() { return this; },
				next() {
					if (i >= n) return { value: undefined, done: true };
					return { value: makeVal(i++), done: false };
				},
				return() {
					state.closed = true;
					return { value: undefined, done: true };
				},
			};
			return { it, state };
		}
		function assertRangeErrorCloses(label, n, makeVal, run) {
			const { it, state } = makeClosingIter(n, makeVal);
			let threwRange = false;
			try {
				run(it);
			} catch (e) {
				if (e instanceof RangeError) {
					threwRange = true;
				} else {
					throw new Error(label + ": unexpected error " + e);
				}
			}
			if (threwRange && !state.closed) {
				throw new Error(label + ": threw RangeError without closing iterator");
			}
		}
	`

	t.Run("ArrayOperations", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "array-limit", prelude+`
			const over = 2060;
			const nums = new Array(over);
			for (let i = 0; i < over; i++) nums[i] = i;
			const objs = new Array(over);
			for (let i = 0; i < over; i++) objs[i] = { i };

			allowSuccessOrRangeError("concat-nums", () => nums.concat([1, 2, 3]));
			allowSuccessOrRangeError("concat-objs", () => objs.concat([{}]));
			allowSuccessOrRangeError("flat-nested", () => [objs.slice(0, 1100), objs.slice(0, 1100)].flat());
			allowSuccessOrRangeError("splice-grow", () => {
				const a = objs.slice(0, 2040);
				a.splice(0, 0, ...objs.slice(0, 30));
			});
			allowSuccessOrRangeError("toSpliced-grow", () => objs.slice(0, 2040).toSpliced(0, 0, ...objs.slice(0, 30)));
			allowSuccessOrRangeError("toSorted-nums", () => nums.toSorted((a, b) => b - a));
			allowSuccessOrRangeError("toSorted-objs", () => objs.toSorted());
			allowSuccessOrRangeError("toReversed-nums", () => nums.toReversed());
			allowSuccessOrRangeError("toReversed-objs", () => objs.toReversed());
			allowSuccessOrRangeError("fill-objs", () => new Array(over).fill({}));
			allowSuccessOrRangeError("push-objs", () => {
				const a = [];
				for (let i = 0; i < over; i++) a.push({ i });
			});
			allowSuccessOrRangeError("unshift-objs", () => {
				const a = objs.slice(0, 2040);
				a.unshift(...objs.slice(0, 30));
			});
			allowSuccessOrRangeError("Array.from-objs", () => Array.from(objs));
			allowSuccessOrRangeError("spread-call", () => ((...a) => a.length)(...objs));
			allowSuccessOrRangeError("destructure-rest", () => {
				const [...r] = objs;
				return r.length;
			});
			allowSuccessOrRangeError("Object.groupBy", () => Object.groupBy(objs, () => "k"));

			// Iterator closing on RangeError overflow for iterator-consuming array ops.
			assertRangeErrorCloses("Array.from-iter", over, i => ({ i }), it => Array.from(it));
			assertRangeErrorCloses("destructure-rest-iter", over, i => ({ i }), it => { const [...r] = it; return r; });
			assertRangeErrorCloses("spread-call-iter", over, i => ({ i }), it => ((...a) => a.length)(...it));
			assertRangeErrorCloses("Object.groupBy-iter", over, i => ({ i }), it => Object.groupBy(it, () => "k"));
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("ArrayFromAsync", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "from-async", prelude+`
			var asyncErr = null;
			var asyncDone = false;
			const { it, state } = makeClosingIter(2060, i => ({ i }));
			Array.fromAsync(it).then(
				() => { asyncDone = true; },
				e => { asyncErr = e; asyncDone = true; }
			);
			globalThis.__asyncState = state;
		`); err != nil {
			t.Fatal(err)
		}
		if _, err := vm.AwaitJobs(ctx); err != nil {
			t.Fatalf("AwaitJobs: %v", err)
		}
		if _, err := runScript(ctx, &vm, "from-async-check", `
			if (!asyncDone) throw new Error("Array.fromAsync did not settle");
			if (asyncErr !== null) {
				if (!(asyncErr instanceof RangeError)) throw new Error("unexpected asyncErr: " + asyncErr);
				if (!globalThis.__asyncState.closed) throw new Error("Array.fromAsync did not close iterator on RangeError");
			}
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("TypedArrayAndArrayBuffer", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "typedarray-limit", prelude+`
			const over = 2060;
			const nums = new Array(over);
			for (let i = 0; i < over; i++) nums[i] = i;
			const ta = new Int32Array(nums);
			if (ta.length !== over) throw new Error("Int32Array(nums) length = " + ta.length);
			const ta2 = new Int32Array(over);
			ta2.set(nums);
			const sliced = ta2.slice(0, over);
			if (sliced.length !== over) throw new Error("ta2.slice length = " + sliced.length);
			allowSuccessOrRangeError("ta2.toSorted-cmp", () => ta2.toSorted((a, b) => b - a));
			const sortedDefault = ta2.toSorted();
			if (sortedDefault[0] !== 0 || sortedDefault[over - 1] !== over - 1) {
				throw new Error("ta2.toSorted() wrong endpoints");
			}

			const objs = new Array(over);
			for (let i = 0; i < over; i++) objs[i] = { valueOf() { return i; } };
			allowSuccessOrRangeError("Int32Array-objs", () => new Int32Array(objs));
			allowSuccessOrRangeError("ta.set-objs", () => ta2.set(objs));

			const ab = new ArrayBuffer(4096, { maxByteLength: 8192 });
			ab.resize(8192);
			const ab2 = ab.transfer(6144);
			if (ab2.byteLength !== 6144) throw new Error("transfer byteLength = " + ab2.byteLength);
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("MapAndSet", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "map-set-limit", prelude+`
			const over = 2060;
			assertRangeErrorCloses("new-Set-iter", over, i => ({ i }), it => new Set(it));
			assertRangeErrorCloses("new-Map-iter", over, i => [i, { i }], it => new Map(it));
			assertRangeErrorCloses("Map.groupBy-iter", over, i => ({ i }), it => Map.groupBy(it, () => "k"));

			const m = new Map();
			const s = new Set();
			allowSuccessOrRangeError("Map.set-over", () => {
				for (let i = 0; i < over; i++) m.set(i, { i });
			});
			allowSuccessOrRangeError("Set.add-over", () => {
				for (let i = 0; i < over; i++) s.add({ i });
			});
			allowSuccessOrRangeError("Map-keys-spread", () => [...m.keys()]);
			allowSuccessOrRangeError("Set-values-spread", () => [...s.values()]);
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("JSON", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "json-limit", prelude+`
			const over = 2060;
			let numParts = "[0";
			let strParts = '["s0"';
			let objParts = '{"k0":0';
			const replacerKeys = ["k0"];
			for (let i = 1; i < over; i++) {
				numParts += "," + i;
				strParts += ',"s' + i + '"';
				objParts += ',"k' + i + '":' + i;
				if (i < 100) replacerKeys.push("k" + i);
			}
			const numArrJSON = numParts + "]";
			const strArrJSON = strParts + "]";
			const objJSON = objParts + "}";

			allowSuccessOrRangeError("JSON.parse-nums", () => JSON.parse(numArrJSON));
			allowSuccessOrRangeError("JSON.parse-strs", () => JSON.parse(strArrJSON));
			allowSuccessOrRangeError("JSON.parse-reviver", () => JSON.parse(strArrJSON, (k, v) => v));
			allowSuccessOrRangeError("JSON.parse-obj", () => JSON.parse(objJSON));

			const obj = {};
			for (let i = 0; i < over; i++) obj["k" + i] = i;
			allowSuccessOrRangeError("JSON.stringify-obj", () => JSON.stringify(obj));
			allowSuccessOrRangeError("JSON.stringify-replacer-fn", () => JSON.stringify(obj, (k, v) => v));
			allowSuccessOrRangeError("JSON.stringify-replacer-arr", () => JSON.stringify(obj, replacerKeys));
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("RegExp", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "regexp-limit", prelude+`
			const over = 2060;
			const s = "a,".repeat(over);
			allowSuccessOrRangeError("replace-str", () => s.replace(/a/g, "b"));
			allowSuccessOrRangeError("replace-fn", () => s.replace(/a/g, () => "b"));
			allowSuccessOrRangeError("split-regexp", () => s.split(/,/));
			allowSuccessOrRangeError("split-str", () => s.split(","));
			allowSuccessOrRangeError("matchAll-toArray", () => s.matchAll(/a/g).toArray());
			allowSuccessOrRangeError("matchAll-spread", () => [...s.matchAll(/a/g)]);
			const manyCaps = new RegExp("()".repeat(over));
			allowSuccessOrRangeError("exec-many-captures", () => manyCaps.exec(""));
			const manyCapsD = new RegExp("()".repeat(over), "d");
			allowSuccessOrRangeError("exec-many-captures-indices", () => manyCapsD.exec(""));
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("Iterator", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "iterator-limit", prelude+`
			const over = 2060;
			assertRangeErrorCloses("Iterator.toArray", over, i => ({ i }), it => Iterator.from(it).toArray());
			assertRangeErrorCloses("Iterator.chunks", over, i => ({ i }), it => Iterator.from(it).chunks(over).next());
			assertRangeErrorCloses("Iterator.windows", over, i => ({ i }), it => Iterator.from(it).windows(over).next());

			// Iterator.zip with > limit input iterators must close all opened iterators on RangeError.
			let closedCount = 0;
			let openedCount = 0;
			const outer = {
				[Symbol.iterator]() { return this; },
				next() {
					if (openedCount >= over) return { value: undefined, done: true };
					openedCount++;
					return {
						value: {
							[Symbol.iterator]() { return this; },
							next() { return { value: 1, done: false }; },
							return() { closedCount++; return { value: undefined, done: true }; },
						},
						done: false,
					};
				},
			};
			let zipThrew = false;
			try {
				Iterator.zip(outer);
			} catch (e) {
				if (e instanceof RangeError) zipThrew = true;
				else throw new Error("Iterator.zip unexpected: " + e);
			}
			if (!zipThrew) throw new Error("Iterator.zip expected RangeError");
			if (closedCount !== openedCount) {
				throw new Error("Iterator.zip closed " + closedCount + " of " + openedCount + " iterators");
			}
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("PollBudgetExhaustion", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
		}{
			{
				name: "array_fill_large_numeric",
				src:  `new Array(200000).fill(1);`,
			},
			{
				name: "typedarray_sort_large",
				src:  `const ta = new Int32Array(200000); for (let i = 0; i < ta.length; i++) ta[i] = ta.length - i; ta.sort();`,
			},
			{
				name: "regexp_match_global",
				src:  `"a".repeat(200000).match(/a/g);`,
			},
			{
				name: "string_replace_global",
				src:  `"a".repeat(200000).replace(/a/g, "b");`,
			},
			{
				name: "json_parse_large",
				src:  `JSON.parse("[" + "1,".repeat(150000) + "1]");`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var vm ekuma.VM
				var runErr error
				polls, _ := ekuma.MeasureVMPoll(&vm, 2, func() {
					_, runErr = runScript(ctx, &vm, tc.name, tc.src)
				})
				if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
					t.Errorf("%s: err = %v (polls=%d), want ErrPollBudgetExceeded", tc.name, runErr, polls)
				}
			})
		}
	})
}
