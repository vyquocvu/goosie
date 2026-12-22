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

func TestTypedArrayPackedAndFromOptimizations(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	fixtures := evalBuiltinScript(t, cx, "ta_fixtures.js", `
		const packedInts = [];
		for (let i = 0; i < 200; i++) packedInts.push(i - 50);
		packedInts.push(-2147483648, 2147483647, 255, 256, -1, 0, 127, 128, -128, -129, 32767, -32768, 65535, 65536);

		const packedNums = [];
		for (let i = 0; i < 140; i++) packedNums.push(i + 0.5);
		packedNums.push(
			NaN, Infinity, -Infinity, -0, +0,
			-0.5, 0.5, 1.5, 2.5, 254.5, 255.5, 256.5, -1.5,
			1e20, -1e20, 4294967296 + 5, -4294967296 - 5,
			2147483647.9, -2147483648.9, 65504, 65520
		);
		({ packedInts, packedNums });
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

	v := evalBuiltinScript(t, cx, "ta_opt.js", `
		const ctors = [
			Int8Array, Uint8Array, Uint8ClampedArray,
			Int16Array, Uint16Array,
			Int32Array, Uint32Array,
			Float16Array, Float32Array, Float64Array,
		];

		function assertSameElements(a, b, label) {
			if (a.length !== b.length) {
				throw new Error(label + ": length " + a.length + " !== " + b.length);
			}
			for (let i = 0; i < a.length; i++) {
				if (!Object.is(a[i], b[i])) {
					throw new Error(label + " at " + i + ": " + a[i] + " !== " + b[i]);
				}
			}
		}

		// Compare fast paths (new Ctor(arr), Ctor.from(arr), ta.set(arr), ta.set(arr, offset))
		// against per-element assignment reference for both PackedInts and PackedNums.
		for (const Ctor of ctors) {
			for (const [label, src] of [["packedInts", packedInts], ["packedNums", packedNums]]) {
				const ref = new Ctor(src.length);
				for (let i = 0; i < src.length; i++) ref[i] = src[i];

				const fromCtor = new Ctor(src);
				assertSameElements(fromCtor, ref, Ctor.name + " ctor " + label);

				const fromStatic = Ctor.from(src);
				assertSameElements(fromStatic, ref, Ctor.name + ".from " + label);

				const fromSet = new Ctor(src.length);
				fromSet.set(src);
				assertSameElements(fromSet, ref, Ctor.name + ".set " + label);

				const fromSetOffset = new Ctor(src.length + 5);
				fromSetOffset.set(src, 3);
				assertSameElements(fromSetOffset.subarray(3, 3 + src.length), ref, Ctor.name + ".set offset " + label);
			}
		}

		// Boxed mixed arrays, including valueOf mutating the source array.
		{
			const arr = [10, 20, { valueOf() { arr[3] = 999; arr.length = 0; return 30; } }, 40];
			const ta = new Int32Array(arr);
			// Per ECMAScript InitializeTypedArrayFromList, IteratorToList collects all elements before ToNumber runs.
			if (ta.length !== 4 || ta[0] !== 10 || ta[1] !== 20 || ta[2] !== 30 || ta[3] !== 40) {
				throw new Error("new Int32Array(mutatingMixed) failed: " + Array.from(ta));
			}
		}
		{
			const arr = [10, 20, { valueOf() { arr[3] = 999; arr.length = 0; return 30; } }, 40];
			const ta = Int32Array.from(arr);
			if (ta.length !== 4 || ta[0] !== 10 || ta[1] !== 20 || ta[2] !== 30 || ta[3] !== 40) {
				throw new Error("Int32Array.from(mutatingMixed) failed: " + Array.from(ta));
			}
		}
		{
			const arr = [1, "2", true, null, undefined, "3.5"];
			const ta = new Float64Array(arr);
			if (ta.length !== 6 || ta[0] !== 1 || ta[1] !== 2 || ta[2] !== 1 || ta[3] !== 0 || !Number.isNaN(ta[4]) || ta[5] !== 3.5) {
				throw new Error("boxed mixed Float64Array failed: " + Array.from(ta));
			}
			const taSet = new Float64Array(arr.length);
			taSet.set(arr);
			assertSameElements(taSet, ta, "boxed mixed set");
		}

		// BigInt TypedArrays must not take the number fast path.
		{
			const bi = new BigInt64Array([1n, -2n, 3n]);
			if (bi.length !== 3 || bi[0] !== 1n || bi[1] !== -2n || bi[2] !== 3n) {
				throw new Error("BigInt64Array ctor failed");
			}
			const bu = BigUint64Array.from([1n, 2n, 3n]);
			if (bu.length !== 3 || bu[0] !== 1n || bu[2] !== 3n) {
				throw new Error("BigUint64Array.from failed");
			}
			let threw = false;
			try { new BigInt64Array([1, 2, 3]); } catch (e) { threw = e instanceof TypeError; }
			if (!threw) throw new Error("BigInt64Array([1,2,3]) should throw TypeError");
			threw = false;
			try { BigInt64Array.from([1, 2, 3]); } catch (e) { threw = e instanceof TypeError; }
			if (!threw) throw new Error("BigInt64Array.from([1,2,3]) should throw TypeError");
		}

		// TypedArray subclass: constructor can mutate source before copying.
		{
			let src = [1, 2, 3, 4];
			class SubInt32 extends Int32Array {
				constructor(len) {
					super(len);
					src[0] = 999;
				}
			}
			const sub = SubInt32.from(src);
			if (!(sub instanceof SubInt32) || sub[0] !== 1 || sub[3] !== 4) {
				throw new Error("SubInt32.from failed: " + Array.from(sub));
			}
			const subCtor = new SubInt32([5, 6, 7]);
			if (!(subCtor instanceof SubInt32) || subCtor.length !== 3 || subCtor[0] !== 5 || subCtor[2] !== 7) {
				throw new Error("new SubInt32 failed");
			}
		}

		// TypedArray.from with mapFn must still invoke mapFn.
		{
			const mapped = Int32Array.from([1, 2, 3], (x, i) => x * 10 + i);
			if (mapped[0] !== 10 || mapped[1] !== 21 || mapped[2] !== 32) {
				throw new Error("Int32Array.from with mapFn failed");
			}
		}

		// Holey array with inherited prototype value.
		{
			const holey = [1, , 3];
			Array.prototype[1] = 42;
			try {
				const a = new Int32Array(holey);
				const b = Int32Array.from(holey);
				if (a[1] !== 42 || b[1] !== 42) {
					throw new Error("holey TypedArray failed: " + a[1] + "," + b[1]);
				}
			} finally {
				delete Array.prototype[1];
			}
		}

		// Modified Array.prototype[Symbol.iterator].
		{
			const origIter = Array.prototype[Symbol.iterator];
			Array.prototype[Symbol.iterator] = function* () { yield 7; yield 8; };
			try {
				const a = new Int32Array([1, 2, 3]);
				const b = Int32Array.from([1, 2, 3]);
				if (a.length !== 2 || a[0] !== 7 || a[1] !== 8 || b.length !== 2 || b[0] !== 7 || b[1] !== 8) {
					throw new Error("modified Symbol.iterator TypedArray failed");
				}
			} finally {
				Array.prototype[Symbol.iterator] = origIter;
			}
		}

		"ok";
	`)
	if !v.IsString() || v.String() != "ok" {
		t.Errorf("got %v, want ok", v)
	}
}
