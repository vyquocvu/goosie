// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestPackedNumsPlainObject(t *testing.T) {
	t.Run("pack_slots_and_reads_writes", func(t *testing.T) {
		cx := newTestContext(t)
		v, err := runScript(cx, "packed_obj_basic", `
			function makeBig(n) {
				const o = {};
				o.t = n;
				o.s = 0;
				for (let i = 0; i < n; i++) {
					o[i] = i * 3 + 1;
				}
				// Add more named properties after packing to exercise slot growth with PackedNums.
				o.a = 10;
				o.b = 20;
				o.c = 30;
				o.d = 40;
				o.e = 50;
				return o;
			}
			const small = makeBig(12);
			const packed = makeBig(20);
			const large = makeBig(200);

			// Literal object with >16 dense numeric keys exercises NewObjectFromProperties + AddIndex.
			const lit = {
				0: 10, 1: 11, 2: 12, 3: 13, 4: 14, 5: 15, 6: 16, 7: 17,
				8: 18, 9: 19, 10: 20, 11: 21, 12: 22, 13: 23, 14: 24, 15: 25,
				16: 26, 17: 27, 0: 99, tag: "ok",
			};

			// Update existing elements and append via literal index (OpSetIndexInt) and dynamic index.
			packed[0] = 100.5;
			packed[20] = 200;
			let sum = 0;
			for (let i = 0; i <= 20; i++) {
				sum += packed[i];
			}
			// Spread / clone preserves PackedNums and slots.
			const cloned = { ...packed };
			({
				small,
				packed,
				large,
				lit,
				cloned,
				sum,
				slotSum: packed.t + packed.s + packed.a + packed.b + packed.c + packed.d + packed.e,
				lit0: lit[0],
				lit17: lit[17],
				litTag: lit.tag,
				cloned0: cloned[0],
				cloned20: cloned[20],
				clonedE: cloned.e,
				keys: Object.keys(packed).join(","),
			});
		`)
		if err != nil {
			t.Fatal(err)
		}
		res := v.Object()
		get := func(name string) heap.Value {
			return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
		}

		if heap.ObjectRaw(get("small").Object()).IsPacked() {
			t.Error("small (12 elems): expected boxed storage before first growth")
		}
		packedObj := get("packed").Object()
		if !heap.ObjectRaw(packedObj).IsPackedNums() || heap.ObjectRaw(packedObj).IsPackedInts() {
			t.Fatalf("packed: IsPackedNums=%t IsPackedInts=%t, want (true, false)",
				heap.ObjectRaw(packedObj).IsPackedNums(), heap.ObjectRaw(packedObj).IsPackedInts())
		}
		if heap.ObjectElemCount(packedObj) != 21 {
			t.Fatalf("packed.ElemCount() = %d, want 21", heap.ObjectElemCount(packedObj))
		}
		largeObj := get("large").Object()
		if !heap.ObjectRaw(largeObj).IsPackedNums() || heap.ObjectRaw(largeObj).IsPackedInts() {
			t.Fatalf("large (200 elems): IsPackedNums=%t IsPackedInts=%t, want (true, false)",
				heap.ObjectRaw(largeObj).IsPackedNums(), heap.ObjectRaw(largeObj).IsPackedInts())
		}
		litObj := get("lit").Object()
		if !heap.ObjectRaw(litObj).IsPackedNums() {
			t.Error("lit (18 elems): expected PackedNums")
		}
		clonedObj := get("cloned").Object()
		if !heap.ObjectRaw(clonedObj).IsPackedNums() {
			t.Error("cloned: expected PackedNums")
		}

		wantSum := 100.5 + 200.0
		for i := 1; i < 20; i++ {
			wantSum += float64(i*3 + 1)
		}
		if got := get("sum").Number(); got != wantSum {
			t.Errorf("sum = %v, want %v", got, wantSum)
		}
		if got := get("slotSum").Number(); got != 170 {
			t.Errorf("slotSum = %v, want 170", got)
		}
		if got := get("lit0").Number(); got != 99 {
			t.Errorf("lit[0] = %v, want 99", got)
		}
		if got := get("lit17").Number(); got != 27 {
			t.Errorf("lit[17] = %v, want 27", got)
		}
		if got := string(get("litTag").String()); got != "ok" {
			t.Errorf("lit.tag = %q, want %q", got, "ok")
		}
		if got := get("cloned0").Number(); got != 100.5 || get("cloned20").Number() != 200 || get("clonedE").Number() != 50 {
			t.Errorf("cloned values = (%v, %v, %v), want (100.5, 200, 50)",
				get("cloned0").Number(), get("cloned20").Number(), get("clonedE").Number())
		}
		wantKeys := "0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,t,s,a,b,c,d,e"
		if got := string(get("keys").String()); got != wantKeys {
			t.Errorf("Object.keys = %q, want %q", got, wantKeys)
		}
	})

	t.Run("sparse_writes_and_widening", func(t *testing.T) {
		cx := newTestContext(t)
		v, err := runScript(cx, "packed_obj_sparse_widen", `
			function makePacked() {
				const o = { label: "x" };
				for (let i = 0; i < 20; i++) o[i] = i;
				return o;
			}
			// Sparse write past end.
			const s1 = makePacked();
			s1[1000] = 42;

			// Gap write (still dense elems with holes).
			const s2 = makePacked();
			s2[23] = 99;

			// Non-number overwrite of existing index.
			const w1 = makePacked();
			w1[5] = "five";

			// Non-number append at len.
			const w2 = makePacked();
			w2[20] = { nested: true };

			({
				s1, s2, w1, w2,
				s1Res: JSON.stringify([s1[0], s1[19], s1[20], s1[1000], s1.label, Object.keys(s1).length]),
				s2Res: JSON.stringify([s2[19], 20 in s2, 22 in s2, s2[23], s2.label]),
				w1Res: JSON.stringify([w1[4], w1[5], w1[6], w1.label]),
				w2Res: JSON.stringify([w2[19], w2[20].nested, w2.label]),
			});
		`)
		if err != nil {
			t.Fatal(err)
		}
		res := v.Object()
		get := func(name string) heap.Value {
			return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
		}
		for _, name := range []string{"s1", "s2", "w1", "w2"} {
			if heap.ObjectRaw(get(name).Object()).IsPacked() {
				t.Errorf("%s: expected unpacked storage", name)
			}
		}
		checks := map[string]string{
			"s1Res": `[0,19,null,42,"x",22]`,
			"s2Res": `[19,false,false,99,"x"]`,
			"w1Res": `[4,"five",6,"x"]`,
			"w2Res": `[19,true,"x"]`,
		}
		for name, want := range checks {
			if got := string(get(name).String()); got != want {
				t.Errorf("%s = %s, want %s", name, got, want)
			}
		}
	})

	t.Run("delete_and_enumeration", func(t *testing.T) {
		cx := newTestContext(t)
		v, err := runScript(cx, "packed_obj_delete", `
			const obj = { name: "bi" };
			for (let i = 0; i < 18; i++) obj[i] = i * 10;
			const d1 = delete obj[0];
			const d2 = delete obj[7];
			const d3 = delete obj[17];
			const forInKeys = [];
			for (const k in obj) forInKeys.push(k);
			({
				obj,
				res: JSON.stringify([
					d1, d2, d3,
					0 in obj, 7 in obj, 17 in obj, 8 in obj,
					obj[0], obj[7], obj[8], obj[17], obj.name,
					Object.keys(obj).join(","),
					forInKeys.join(","),
				]),
			});
		`)
		if err != nil {
			t.Fatal(err)
		}
		res := v.Object()
		get := func(name string) heap.Value {
			return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
		}
		if heap.ObjectRaw(get("obj").Object()).IsPacked() {
			t.Error("obj: expected unpacked after delete")
		}
		want := `[true,true,true,false,false,false,true,null,null,80,null,"bi","1,2,3,4,5,6,8,9,10,11,12,13,14,15,16,name","1,2,3,4,5,6,8,9,10,11,12,13,14,15,16,name"]`
		if got := string(get("res").String()); got != want {
			t.Errorf("res = %s, want %s", got, want)
		}
	})

	t.Run("prototype_setters_and_custom_proto", func(t *testing.T) {
		cx := newTestContext(t)
		v, err := runScript(cx, "packed_obj_proto", `
			const log = [];

			// 1. Custom prototype must not pack.
			const customProto = {};
			const customObj = Object.create(customProto);
			for (let i = 0; i < 20; i++) customObj[i] = i;

			// 2. Pack an object, then attach a prototype with a setter at index 20 and index 5.
			const o1 = { kind: "reproto" };
			for (let i = 0; i < 20; i++) o1[i] = i;
			const setterProto = {};
			Object.defineProperty(setterProto, "20", {
				get() { return 777; },
				set(val) { log.push("set20:" + val); },
			});
			Object.defineProperty(setterProto, "5", {
				set(val) { log.push("set5:" + val); },
			});
			Object.setPrototypeOf(o1, setterProto);
			// Existing own index 5 does not trigger prototype setter.
			o1[5] = 55;
			// New index 20 triggers prototype setter (via both OpSetIndex and OpSetIndexInt).
			o1[20] = 123;
			let k20 = 20;
			o1[k20] = 456;
			const read20 = o1[20];

			// 3. Packed object becomes a prototype itself.
			const base = {};
			for (let i = 0; i < 20; i++) base[i] = i + 100;
			const child = Object.create(base);
			const inherited3 = child[3];
			child[3] = 999;

			// 4. Define setter on Object.prototype after packing o2.
			const o2 = {};
			for (let i = 0; i < 20; i++) o2[i] = i;
			Object.defineProperty(Object.prototype, "20", {
				configurable: true,
				get() { return 888; },
				set(val) { log.push("objProtoSet20:" + val); },
			});
			try {
				o2[20] = 321;
				let idx = 20;
				o2[idx] = 654;
				var readObjProto20 = o2[20];
				// New plain object created while ProtoElemsDirty is set must not pack.
				var afterDirty = {};
				for (let i = 0; i < 20; i++) afterDirty[i] = i;
			} finally {
				delete Object.prototype[20];
			}

			({
				customObj,
				afterDirty,
				summary: JSON.stringify([
					o1[5], read20, 20 in o1, Object.hasOwn(o1, "20"),
					inherited3, child[3], base[3],
					readObjProto20, Object.hasOwn(o2, "20"),
					log,
				]),
			});
		`)
		if err != nil {
			t.Fatal(err)
		}
		res := v.Object()
		get := func(name string) heap.Value {
			return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
		}
		if heap.ObjectRaw(get("customObj").Object()).IsPacked() {
			t.Error("customObj: expected boxed storage for custom prototype")
		}
		if heap.ObjectRaw(get("afterDirty").Object()).IsPacked() {
			t.Error("afterDirty: expected boxed storage while ProtoElemsDirty is true")
		}
		want := `[55,777,true,false,103,999,103,888,false,["set20:123","set20:456","objProtoSet20:321","objProtoSet20:654"]]`
		if got := string(get("summary").String()); got != want {
			t.Errorf("summary = %s, want %s", got, want)
		}
	})

	t.Run("incgetindex_unroll_on_packed_object", func(t *testing.T) {
		cx := newTestContext(t)
		v, err := runScript(cx, "packed_obj_incgetindex", `
			function sum3(obj, i0, i1, i2, s) {
				const r = s + obj[++i0] + obj[++i1] + obj[++i2];
				return [r, i0, i1, i2, obj.tag];
			}
			const obj = { tag: "plain" };
			for (let k = 0; k < 30; k++) {
				obj[k] = k + 0.5;
			}
			({
				obj,
				sum3,
				inBounds: JSON.stringify(sum3(obj, 0, 10, 20, 100)),
				outOfBounds: JSON.stringify(sum3(obj, 0, 10, 29, 100)),
			});
		`)
		if err != nil {
			t.Fatal(err)
		}
		res := v.Object()
		get := func(name string) heap.Value {
			return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
		}
		if !heap.ObjectRaw(get("obj").Object()).IsPackedNums() {
			t.Fatal("obj: expected PackedNums")
		}
		fn := heap.ObjectFn(get("sum3").Object())
		found, aliased, unroll := hasUnrollableIncGetIndex(fn.Code().Code())
		if !found || aliased || !unroll {
			t.Fatalf("sum3 unroll = (found=%t, aliased=%t, unroll=%t), want (true, false, true)", found, aliased, unroll)
		}
		// 100 + 1.5 + 11.5 + 21.5 = 134.5
		if got := string(get("inBounds").String()); got != `[134.5,1,11,21,"plain"]` {
			t.Errorf("inBounds = %s, want [134.5,1,11,21,\"plain\"]", got)
		}
		if got := string(get("outOfBounds").String()); got != `[null,1,11,30,"plain"]` {
			t.Errorf("outOfBounds = %s, want [null,1,11,30,\"plain\"]", got)
		}
	})
}

func TestBoxedGetIndexBitwiseFusionAndPostIncDiscard(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "boxed_bitwise_and_postinc_discard", `
		function amStep(a, w, i, j, n) {
			let acc = 0;
			while (--n >= 0) {
				const l = a[i] & 0x3fff;
				const h = a[i++] >> 14;
				acc += l + h;
				w[j++] = (l + h) & 0xfffffff;
			}
			return [acc, i, j];
		}

		// Backward-filled arrays stay boxed []Value (as in crypto.js bnpCopyTo / bnpSquareTo).
		const aBoxed = new Array();
		const wBoxed = new Array();
		for (let k = 25; k >= 0; --k) {
			aBoxed[k] = (k << 14) | (k + 7);
			wBoxed[k] = 0;
		}
		const rBoxed = amStep(aBoxed, wBoxed, 0, 0, 26);

		// Also test boxed edge cases: non-number, >int64 float, negative, hole, out-of-bounds.
		function bitOps(arr, idx) {
			return [arr[idx] & 0xff, arr[idx] >> 4];
		}
		const mixed = [0x1234, -32, 1e25, "0x55", , 0x7fffffff];
		const rMixed = [
			bitOps(mixed, 0),
			bitOps(mixed, 1),
			bitOps(mixed, 2),
			bitOps(mixed, 3),
			bitOps(mixed, 4),
			bitOps(mixed, 5),
		];

		// Test OpPostInc FlagDiscard fallbacks: out-of-bounds append, non-integer j, non-int64 bv, -0.
		function postIncSet(w, j, l) {
			w[j++] = l & 0xffff;
			return j;
		}
		const grow = [];
		const j1 = postIncSet(grow, 0, 0x12345);
		const j2 = postIncSet(grow, 1.5, 0x23456);
		const j3 = postIncSet(grow, 1, 1e25);
		const j4 = postIncSet(grow, -0, 0xabcd);

		// Test OpPostIncGetIndex FlagDiscard fallbacks: hole, OOB, string, non-int, -0.
		function postIncGet(a, i) {
			const v = a[i++] >> 1;
			return [v, i];
		}
		const gArr = [10, , 30];
		const rGet = [
			postIncGet(gArr, 0),
			postIncGet(gArr, 1),
			postIncGet(gArr, 5),
			postIncGet(gArr, -0),
			postIncGet({ 0: 42 }, 0),
		];

		// Test live pre-increment destination (must NOT be discarded).
		function liveKey(a, w, i, j, l) {
			let x, y;
			const v = a[x = i++] >> 1;
			w[y = j++] = l & 0xff;
			return [v, x, i, y, j, w[y]];
		}
		const rLive = liveKey([20, 40], [0, 0], 0, 1, 0x1ab);

		({
			aBoxed,
			wBoxed,
			rBoxed: JSON.stringify(rBoxed),
			wSum: wBoxed.reduce((p, c) => p + c, 0),
			rMixed: JSON.stringify(rMixed),
			grow: JSON.stringify([j1, j2, j3, j4, grow[0], grow[1], grow["1.5"]]),
			rGet: JSON.stringify(rGet),
			rLive: JSON.stringify(rLive),
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	res := v.Object()
	get := func(name string) heap.Value {
		return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name))))
	}
	if heap.ObjectRaw(get("aBoxed").Object()).IsPacked() || heap.ObjectRaw(get("wBoxed").Object()).IsPacked() {
		t.Error("expected backward-filled arrays to exercise boxed elems path")
	}
	// sum_{k=0..25} ((k+7) + k) = 2*(25*26/2) + 26*7 = 650 + 182 = 832.
	if got := string(get("rBoxed").String()); got != `[832,26,26]` {
		t.Errorf("rBoxed = %s, want [832,26,26]", got)
	}
	if got := get("wSum").Number(); got != 832 {
		t.Errorf("wSum = %v, want 832", got)
	}
	if got := string(get("rMixed").String()); got != `[[52,291],[224,-2],[0,-134217728],[85,5],[0,0],[255,134217727]]` {
		t.Errorf("rMixed = %s", got)
	}
	if got := string(get("grow").String()); got != `[1,2.5,2,1,43981,0,13398]` {
		t.Errorf("grow = %s, want [1,2.5,2,1,43981,0,13398]", got)
	}
	if got := string(get("rGet").String()); got != `[[5,1],[0,2],[0,6],[5,1],[21,1]]` {
		t.Errorf("rGet = %s, want [[5,1],[0,2],[0,6],[5,1],[21,1]]", got)
	}
	if got := string(get("rLive").String()); got != `[10,0,1,1,2,171]` {
		t.Errorf("rLive = %s, want [10,0,1,1,2,171]", got)
	}
}
