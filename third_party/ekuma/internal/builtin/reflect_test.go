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

func TestReflectApply(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	fixtures := evalBuiltinScript(t, cx, "reflect_apply.js", `
		"use strict";

		function assertThrows(name, errCtor, fn) {
			let caught = null;
			try {
				fn();
			} catch (e) {
				caught = e;
			}
			if (!(caught instanceof errCtor)) {
				throw new Error(name + ": expected " + errCtor.name + ", got " + caught);
			}
		}

		// Non-callable target throws TypeError before validating argumentList.
		assertThrows("non-callable number", TypeError, () => Reflect.apply(42, null, null));
		assertThrows("non-callable object", TypeError, () => Reflect.apply({}, null, []));
		assertThrows("non-callable proxy", TypeError, () => Reflect.apply(new Proxy({}, {}), null, []));

		// Non-object argumentList (including null/undefined and missing 3rd arg) throws TypeError.
		function id(x) { return x; }
		assertThrows("missing argumentList", TypeError, () => Reflect.apply(id, null));
		assertThrows("undefined argumentList", TypeError, () => Reflect.apply(id, null, undefined));
		assertThrows("null argumentList", TypeError, () => Reflect.apply(id, null, null));
		assertThrows("number argumentList", TypeError, () => Reflect.apply(id, null, 123));
		assertThrows("string argumentList", TypeError, () => Reflect.apply(id, null, "abc"));

		// Sparse array exceeding MaxCallArgs throws RangeError.
		const tooBigSparse = new Array((1 << 24) + 1);
		assertThrows("sparse too many args", RangeError, () => Reflect.apply(id, null, tooBigSparse));

		// Packed int, packed float, and boxed dense arrays.
		const packedInts = [];
		for (let i = 0; i < 200; i++) packedInts.push(i);
		const packedNums = [];
		for (let i = 0; i < 200; i++) packedNums.push(i + 0.5);
		const boxedDense = ["a", 1, true, null, undefined, { k: 2 }];

		function sumWithThis() {
			let s = this.base;
			for (let i = 0; i < arguments.length; i++) s += arguments[i];
			return s;
		}
		const wantInts = 199 * 200 / 2;
		const wantNums = wantInts + 200 * 0.5;
		const rInts = Reflect.apply(sumWithThis, { base: 10 }, packedInts);
		if (rInts !== wantInts + 10) throw new Error("packedInts: got " + rInts);
		const rNums = Reflect.apply(sumWithThis, { base: 10 }, packedNums);
		if (rNums !== wantNums + 10) throw new Error("packedNums: got " + rNums);

		// Native target (Math.max) with packed array.
		const rNative = Reflect.apply(Math.max, null, packedInts);
		if (rNative !== 199) throw new Error("native Math.max: got " + rNative);

		// Bound target with bound this and pre-bound arguments.
		const boundSum = sumWithThis.bind({ base: 100 }, 5, 7);
		const rBound = Reflect.apply(boundSum, { base: 999 }, packedInts);
		if (rBound !== wantInts + 100 + 5 + 7) throw new Error("bound target: got " + rBound);

		// Callable Proxy target.
		let proxySeenThis = null;
		const proxyTarget = new Proxy(sumWithThis, {
			apply(target, thisArg, argArray) {
				proxySeenThis = thisArg;
				return target.apply(thisArg, argArray);
			},
		});
		const receiver = { base: 3 };
		const rProxyTarget = Reflect.apply(proxyTarget, receiver, packedInts);
		if (rProxyTarget !== wantInts + 3 || proxySeenThis !== receiver) {
			throw new Error("proxy target: got " + rProxyTarget);
		}

		// Class constructor target cannot be called without new.
		class C {}
		assertThrows("class constructor target", TypeError, () => Reflect.apply(C, null, packedInts));

		// Boxed dense array.
		const rBoxed = Reflect.apply(function() {
			return [arguments.length, arguments[0], arguments[1], arguments[2], arguments[3], arguments[4], arguments[5].k].join(",");
		}, null, boxedDense);
		if (rBoxed !== "6,a,1,true,,,2") throw new Error("boxedDense: got " + rBoxed);

		// Snapshot semantics: mutating argumentList inside callee does not affect arguments.
		const snap = [10, 20, 30];
		const rSnap = Reflect.apply(function(a, b, c) {
			snap[0] = 999;
			snap.length = 0;
			return a + b + c + arguments[2];
		}, null, snap);
		if (rSnap !== 90) throw new Error("snapshot: got " + rSnap);

		// Sparse array with holes, including inherited prototype getter at hole index.
		const sparseProto = {};
		let protoHoleGetterCalls = 0;
		Object.defineProperty(sparseProto, 1, {
			get() {
				protoHoleGetterCalls++;
				return 42;
			},
			configurable: true,
		});
		const sparse = [1, , 3];
		Object.setPrototypeOf(sparse, sparseProto);
		const rSparse = Reflect.apply(function(a, b, c) { return a + b + c; }, null, sparse);
		if (rSparse !== 46 || protoHoleGetterCalls !== 1) {
			throw new Error("sparse hole proto getter: got " + rSparse + " calls=" + protoHoleGetterCalls);
		}

		// Dense array with modified prototype getter must NOT invoke prototype getter.
		const denseWithProto = [10, 20, 30];
		Object.setPrototypeOf(denseWithProto, sparseProto);
		const rDenseProto = Reflect.apply(function(a, b, c) { return a + b + c; }, null, denseWithProto);
		if (rDenseProto !== 60 || protoHoleGetterCalls !== 1) {
			throw new Error("dense modified proto: got " + rDenseProto + " calls=" + protoHoleGetterCalls);
		}

		// Array with own accessor property.
		let ownGetterCalls = 0;
		const withGetter = [1, 2, 3];
		Object.defineProperty(withGetter, 1, {
			get() {
				ownGetterCalls++;
				return 20;
			},
			configurable: true,
		});
		const rGetter = Reflect.apply(function(a, b, c) { return a + b + c; }, null, withGetter);
		if (rGetter !== 24 || ownGetterCalls !== 1) {
			throw new Error("own getter: got " + rGetter + " calls=" + ownGetterCalls);
		}

		// Plain array-like object.
		const arrayLike = { 0: "x", 1: "y", 2: "z", length: 3 };
		const rArrayLike = Reflect.apply(function(a, b, c) { return a + b + c; }, null, arrayLike);
		if (rArrayLike !== "xyz") throw new Error("arrayLike: got " + rArrayLike);

		// Proxy argumentList invokes get traps for length and indices in order.
		const trapLog = [];
		const proxyArgs = new Proxy([7, 8], {
			get(target, prop, receiver) {
				trapLog.push(String(prop));
				return Reflect.get(target, prop, receiver);
			},
		});
		const rProxyArgs = Reflect.apply(function(a, b) { return a * 10 + b; }, null, proxyArgs);
		if (rProxyArgs !== 78 || trapLog.join(",") !== "length,0,1") {
			throw new Error("proxyArgs: got " + rProxyArgs + " log=" + trapLog.join(","));
		}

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
		t.Error("packedInts was unpacked by Reflect.apply")
	}
	if !arrayPackingOf(getFixture("packedNums")).IsPackedNums() {
		t.Error("packedNums was unpacked by Reflect.apply")
	}
}

func BenchmarkReflectApplyPackedArray(b *testing.B) {
	cases := []struct {
		name  string
		setup string
		src   string
	}{
		{
			name: "ClosurePackedInts",
			setup: `
				const arr = [];
				for (let i = 0; i < 200; i++) arr.push(i);
				function sum() {
					let s = 0;
					for (let i = 0; i < arguments.length; i++) s += arguments[i];
					return s;
				}
			`,
			src: `var r = 0; for (var i = 0; i < 100; i++) r += Reflect.apply(sum, null, arr); r;`,
		},
		{
			name: "ClosurePackedNums",
			setup: `
				const arr = [];
				for (let i = 0; i < 200; i++) arr.push(i + 0.5);
				function sum() {
					let s = 0;
					for (let i = 0; i < arguments.length; i++) s += arguments[i];
					return s;
				}
			`,
			src: `var r = 0; for (var i = 0; i < 100; i++) r += Reflect.apply(sum, null, arr); r;`,
		},
		{
			name: "NativePackedInts",
			setup: `
				const arr = [];
				for (let i = 0; i < 200; i++) arr.push(i);
			`,
			src: `var r = 0; for (var i = 0; i < 100; i++) r += Reflect.apply(Math.max, null, arr); r;`,
		},
		{
			name: "ClosureBoxedDense",
			setup: `
				const arr = [];
				for (let i = 0; i < 200; i++) arr.push(i % 2 === 0 ? i : "x");
				function count() { return arguments.length; }
			`,
			src: `var r = 0; for (var i = 0; i < 100; i++) r += Reflect.apply(count, null, arr); r;`,
		},
	}

	for _, tc := range cases {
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
