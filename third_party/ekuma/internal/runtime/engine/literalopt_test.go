// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestFusedObjectLiteralSemantics(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "fused_obj_lit", `
		let protoSetterCalls = 0;
		Object.defineProperty(Object.prototype, "a", {
			set() { protoSetterCalls++; },
			configurable: true,
		});
		Object.prototype.inherited = 42;

		function make1(x) { return { a: x }; }
		function make2(l, r) { return { left: l, right: r }; }
		function make3(a, b, c) { return { c, a, b }; }
		function make4(a, b, c, d) { return { a, b, c, d }; }

		const o1 = make1(10);
		const o2 = make2(1, 2);
		const o3 = make3(1, 2, 3);
		const o4 = make4(1, 2, 3, 4);

		// Mutate finalShape transitions after initial creation, then create another literal.
		o2.extra = 99;
		const o2b = make2(3, 4);

		// Anonymous function naming.
		const fnObj = { myFn: function() {} };

		// Self-referencing evaluation order.
		let self = { a: 5, b: 6 };
		self = { a: self.a + 1, b: self.b + 2 };

		const o1Inherited = o1.inherited;
		const d = Object.getOwnPropertyDescriptor(o1, "a");
		delete Object.prototype.a;
		delete Object.prototype.inherited;

		({
			protoSetterCalls,
			o1a: o1.a,
			o1Inherited,
			descOk: d.value === 10 && d.writable && d.enumerable && d.configurable,
			o2Keys: Object.keys(o2).join(),
			o2bKeys: Object.keys(o2b).join(),
			o2bVals: o2b.left + "," + o2b.right,
			o3Keys: Object.keys(o3).join(),
			o4Keys: Object.keys(o4).join(),
			fnName: fnObj.myFn.name,
			selfVals: self.a + "," + self.b,
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	res := v.Object()
	checkStr := func(key, want string) {
		t.Helper()
		got := string(cx.ToString(cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(key))))))
		if got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	checkStr("protoSetterCalls", "0")
	checkStr("o1a", "10")
	checkStr("o1Inherited", "42")
	checkStr("descOk", "true")
	checkStr("o2Keys", "left,right,extra")
	checkStr("o2bKeys", "left,right")
	checkStr("o2bVals", "3,4")
	checkStr("o3Keys", "c,a,b")
	checkStr("o4Keys", "a,b,c,d")
	checkStr("fnName", "myFn")
	checkStr("selfVals", "6,8")
}

func TestNumericConstantArrayTemplateCloning(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "num_const_arr", `
		function makeNumArr() {
			return [0, 1.5, -0, 3.5, 4, 5, 6, 7, 8, 9];
		}
		function makeMixedArr() {
			return [0, "x", 2];
		}
		function makeHoleyArr() {
			return [1, , 3];
		}

		const a = makeNumArr();
		const b = makeNumArr();
		b[0] = 99;
		b.push(10);

		const c = makeNumArr();
		c.pop();

		const d = makeNumArr();
		d.shift();

		const e = makeNumArr();
		e.reverse();

		const f = makeNumArr();
		f.splice(1, 2, 42);

		const g = makeNumArr();
		g.length = 2;

		const h = makeNumArr();
		h[1] = "str";

		const k = makeNumArr();
		for (let i = 0; i < 3; i++) {
			k[0] += 1;
			k[1]++;
		}

		const fresh = makeNumArr();
		const mixed = makeMixedArr();
		const holey = makeHoleyArr();

		({
			a,
			fresh,
			mixed,
			holey,
			bLen: b.length,
			b0: b[0],
			b10: b[10],
			cLen: c.length,
			dLen: d.length,
			d0: d[0],
			e0: e[0],
			fLen: f.length,
			f1: f[1],
			gLen: g.length,
			h1: h[1],
			k0: k[0],
			k1: k[1],
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	res := v.Object()
	getObj := func(name string) *heap.Object {
		return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name)))).Object()
	}
	if !heap.ObjectRaw(getObj("a")).IsPackedNums() {
		t.Error("a: expected PackedNums")
	}
	if !heap.ObjectRaw(getObj("fresh")).IsPackedNums() {
		t.Error("fresh: expected PackedNums")
	}
	if heap.ObjectRaw(getObj("mixed")).IsPackedNums() {
		t.Error("mixed: expected non-PackedNums")
	}
	if heap.ObjectRaw(getObj("holey")).IsPackedNums() {
		t.Error("holey: expected non-PackedNums")
	}
	fresh := getObj("fresh")
	if heap.ObjectElemCount(fresh) != 10 {
		t.Fatalf("fresh.ElemCount() = %d, a.ElemCount() = %d", heap.ObjectElemCount(fresh), heap.ObjectElemCount(getObj("a")))
	}
	if el, ok := heap.ObjectElementAt(fresh, 0); !ok || el.Number() != 0 {
		t.Errorf("fresh[0] = %v, want 0", el)
	}
	if el, ok := heap.ObjectElementAt(fresh, 1); !ok || el.Number() != 1.5 {
		t.Errorf("fresh[1] = %v, want 1.5", el)
	}
	if el, ok := heap.ObjectElementAt(fresh, 9); !ok || el.Number() != 9 {
		t.Errorf("fresh[9] = %v, want 9", el)
	}
	checkNum := func(key string, want float64) {
		t.Helper()
		got := cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(key)))).Number()
		if got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	checkNum("bLen", 11)
	checkNum("b0", 99)
	checkNum("b10", 10)
	checkNum("cLen", 9)
	checkNum("dLen", 9)
	checkNum("d0", 1.5)
	checkNum("e0", 9)
	checkNum("fLen", 9)
	checkNum("f1", 42)
	checkNum("gLen", 2)
	checkNum("k0", 3)
	checkNum("k1", 4.5)
	if got := string(cx.ToString(cx.Get(res, heap.NamedKey(cx.Intern("h1"))))); got != "str" {
		t.Errorf("h1 = %q, want %q", got, "str")
	}
}

func TestSharedPackedNumsFastReadsAndCompoundUpdates(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "shared_packed_nums_ops", `
		function makeArr() {
			return [10, 20, 30, 40, 50, 60, 70, 80, 90, 100];
		}

		// Read-only accesses on a shared PackedNums literal: dynamic a[i], constant a[0],
		// fused a[i] + x, fused a[i] & mask, and constant-index a[0] + x.
		const r = makeArr();
		let sumDyn = 0;
		let sumAdd = 0;
		let sumMask = 0;
		for (let i = 0; i < r.length; i++) {
			const v = r[i];
			sumDyn += v;
			sumAdd += r[i] + 1;
			sumMask += r[i] & 0x1f;
		}
		const c0 = r[0];
		const c0Add = r[0] + 5;

		// Compound updates on shared PackedNums literals: constant index += 1 and dynamic index -= 1.
		const m1 = makeArr();
		m1[0] += 1;
		m1[0] += 1;
		const m2 = makeArr();
		for (let i = 0; i < m2.length; i++) {
			m2[i] -= 1;
		}

		const fresh = makeArr();
		({
			r,
			fresh,
			sumDyn,
			sumAdd,
			sumMask,
			c0,
			c0Add,
			m1_0: m1[0],
			m1_1: m1[1],
			m2_0: m2[0],
			m2_9: m2[9],
			fresh0: fresh[0],
			fresh9: fresh[9],
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	res := v.Object()
	getObj := func(name string) *heap.Object {
		return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name)))).Object()
	}
	if !heap.ObjectRaw(getObj("r")).IsPackedNums() {
		t.Error("r: expected PackedNums")
	}
	if !heap.ObjectRaw(getObj("fresh")).IsPackedNums() {
		t.Error("fresh: expected PackedNums")
	}
	checkNum := func(key string, want float64) {
		t.Helper()
		got := cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(key)))).Number()
		if got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	// sum(10..100) = 550; sumAdd = 550 + 10 = 560;
	// (10&31)+(20&31)+(30&31)+(40&31)+(50&31)+(60&31)+(70&31)+(80&31)+(90&31)+(100&31)
	// = 10 + 20 + 30 + 8 + 18 + 28 + 6 + 16 + 26 + 4 = 166
	checkNum("sumDyn", 550)
	checkNum("sumAdd", 560)
	checkNum("sumMask", 166)
	checkNum("c0", 10)
	checkNum("c0Add", 15)
	checkNum("m1_0", 12)
	checkNum("m1_1", 20)
	checkNum("m2_0", 9)
	checkNum("m2_9", 99)
	checkNum("fresh0", 10)
	checkNum("fresh9", 100)
}
