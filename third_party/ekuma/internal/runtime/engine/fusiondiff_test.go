// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func newDiffContext(tb testing.TB) *engine.ExecutionContext {
	tb.Helper()
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	return cx
}

func newDiffContextTier(tb testing.TB, tier uint8) *engine.ExecutionContext {
	tb.Helper()
	cx := newDiffContext(tb)
	engine.SetExecTier(cx, tier)
	return cx
}

// snapshotOutcome converts the result or error of evaluating a script in cx into a canonical
// string comparing primitive types, -0 vs +0, NaN, array holes, TypedArray elements, plain object
// properties, and thrown JS error types.
func snapshotOutcome(cx *engine.ExecutionContext, v heap.Value, err error) string {
	return snapshotOutcomeMode(cx, v, err, false)
}

func snapshotOutcomeWithStack(cx *engine.ExecutionContext, v heap.Value, err error) string {
	return snapshotOutcomeMode(cx, v, err, true)
}

func snapshotOutcomeMode(cx *engine.ExecutionContext, v heap.Value, err error, includeStack bool) string {
	var out string
	cx.Run(func() {
		if err != nil {
			if ex, ok := errors.AsType[*heap.Error](err); ok {
				out = "THROW:" + snapshotErrorMode(cx, ex.Value, includeStack)
				return
			}
			out = "ERR:" + err.Error()
			return
		}
		out = "OK:" + snapshotValue(cx, v, map[*heap.Object]int{}, 0)
	})
	return out
}

var stackLocPattern = regexp.MustCompile(`:\d+:\d+`)

func snapshotError(cx *engine.ExecutionContext, v heap.Value) string {
	return snapshotErrorMode(cx, v, false)
}

func snapshotErrorMode(cx *engine.ExecutionContext, v heap.Value, includeStack bool) string {
	if v.IsObject() {
		o := v.Object()
		lookupString := func(prop string) (string, bool) {
			key := heap.NamedKey(cx.Intern(wtf8.String(prop)))
			// Walk prototype chain without invoking JS getters.
			for cur := o; cur != nil; cur = cx.ProtoOf(cur) {
				if d, ok := cx.GetOwnProperty(cur, key); ok && !d.IsAccessor() && d.Value().IsString() {
					return string(d.Value().String()), true
				}
			}
			return "", false
		}
		name, hasName := lookupString("name")
		if !hasName {
			return "Object"
		}
		if !includeStack {
			return name
		}
		msg, _ := lookupString("message")
		var locs []string
		if stack, ok := cx.ErrorStack(v); ok {
			locs = stackLocPattern.FindAllString(string(stack), -1)
		}
		return fmt.Sprintf("%s:%q@%s", name, msg, strings.Join(locs, ","))
	}
	return snapshotValue(cx, v, map[*heap.Object]int{}, 0)
}

func snapshotValue(cx *engine.ExecutionContext, v heap.Value, seen map[*heap.Object]int, depth int) string {
	switch {
	case v.IsUndefined():
		return "undefined"
	case v.IsNull():
		return "null"
	case v.IsBool():
		if heap.ToBoolean(v) {
			return "true"
		}
		return "false"
	case v.IsNumber():
		n := v.Number()
		if math.IsNaN(n) {
			return "NaN"
		}
		if n == 0 {
			if math.Signbit(n) {
				return "-0"
			}
			return "0"
		}
		return strconv.FormatFloat(n, 'g', -1, 64)
	case v.IsString():
		return strconv.Quote(string(v.String()))
	case v.IsBigInt():
		return v.BigInt().String() + "n"
	case v.IsSymbol():
		return "Symbol"
	case !v.IsObject():
		return fmt.Sprintf("<%v>", v)
	}

	o := v.Object()
	if id, ok := seen[o]; ok {
		return fmt.Sprintf("<ref#%d>", id)
	}
	if depth >= 8 {
		return "<depth>"
	}
	seen[o] = len(seen)

	if heap.ObjectFn(o) != nil {
		return "Function"
	}

	var b strings.Builder
	switch heap.ObjectClass(o) {
	case heap.ClassArray:
		b.WriteByte('[')
		n := heap.ObjectLength(o)
		limit := min(n, uint32(64))
		for idx := range limit {
			if idx > 0 {
				b.WriteByte(',')
			}
			if d, ok := cx.GetOwnProperty(o, heap.IndexKey(idx)); ok {
				if d.IsAccessor() {
					b.WriteString("<acc>")
				} else {
					b.WriteString(snapshotValue(cx, d.Value(), seen, depth+1))
				}
			} else {
				b.WriteString("<hole>")
			}
		}
		if n > limit {
			fmt.Fprintf(&b, ",...(%d)", n)
		}
		b.WriteByte(']')
	case heap.ClassTypedArray:
		b.WriteString("TA[")
		keys := cx.OwnKeys(o)
		limit := min(len(keys), 64)
		for idx := range limit {
			if idx > 0 {
				b.WriteByte(',')
			}
			if d, ok := cx.GetOwnProperty(o, keys[idx]); ok {
				b.WriteString(snapshotValue(cx, d.Value(), seen, depth+1))
			}
		}
		if len(keys) > limit {
			fmt.Fprintf(&b, ",...(%d)", len(keys))
		}
		b.WriteByte(']')
	default:
		b.WriteByte('{')
		keys := cx.OwnKeys(o)
		for idx, k := range keys {
			if idx > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(string(cx.KeyString(k))))
			b.WriteByte(':')
			if d, ok := cx.GetOwnProperty(o, k); ok {
				if d.IsAccessor() {
					b.WriteString("<acc>")
				} else {
					b.WriteString(snapshotValue(cx, d.Value(), seen, depth+1))
				}
			} else {
				b.WriteString("<missing>")
			}
		}
		b.WriteByte('}')
	}
	return b.String()
}

func newSlowRefContext(tb testing.TB) *engine.ExecutionContext {
	tb.Helper()
	cx := newDiffContextTier(tb, engine.ExecTierSlow)
	engine.SetDisableQuietKernels(cx, true)
	return cx
}

func assertFusionDiff(tb testing.TB, cxFast, cxQuiet, cxRef, cxUnopt *engine.ExecutionContext, src string) {
	tb.Helper()
	u, err := engine.ParseUnboundScript(nil, "fusion_diff.js", src)
	if err != nil {
		tb.Fatalf("ParseUnboundScript failed: %v\nsource:\n%s", err, src)
	}
	fastScript := cxFast.BindScript(u)
	quietScript := cxQuiet.BindScript(u)
	refScript, err := engine.BindUnfusedScript(cxRef, u)
	if err != nil {
		tb.Fatalf("BindUnfusedScript failed: %v\nsource:\n%s", err, src)
	}
	unoptScript, err := engine.ParseUnoptimizedScript(cxUnopt, "fusion_diff.js", wtf8.FromValidUTF8(nil, src))
	if err != nil {
		tb.Fatalf("ParseUnoptimizedScript failed: %v\nsource:\n%s", err, src)
	}
	fastVal, _, fastErr := fastScript.ScriptEvaluation()
	quietVal, _, quietErr := quietScript.ScriptEvaluation()
	refVal, _, refErr := refScript.ScriptEvaluation()
	unoptVal, _, unoptErr := unoptScript.ScriptEvaluation()

	gotFast := snapshotOutcomeWithStack(cxFast, fastVal, fastErr)
	gotQuiet := snapshotOutcomeWithStack(cxQuiet, quietVal, quietErr)
	gotRef := snapshotOutcomeWithStack(cxRef, refVal, refErr)
	gotUnopt := snapshotOutcomeWithStack(cxUnopt, unoptVal, unoptErr)
	if gotFast != gotRef {
		tb.Errorf("fast vs slow-unfused mismatch:\n  fast: %s\n  ref:  %s\nsource:\n%s", gotFast, gotRef, src)
	}
	if gotQuiet != gotRef {
		tb.Errorf("quiet vs slow-unfused mismatch:\n  quiet: %s\n  ref:   %s\nsource:\n%s", gotQuiet, gotRef, src)
	}
	if gotUnopt != gotRef {
		tb.Errorf("slow-unoptimized vs slow-unfused mismatch:\n  unopt: %s\n  ref:   %s\nsource:\n%s", gotUnopt, gotRef, src)
	}
}

func TestFusionDifferential(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "IncGetIndex_Unroll_And_Aliasing_PackedNums",
			src: `(function() {
				function unrollNormal(a, i, b, s) {
					let j = i + 1;
					return [s + a[++i] + a[++b] + a[++j], a, i, b, j, s];
				}
				function aliasReceiverFirst(a, i, b, s) {
					let j = i + 1;
					a = a[++i];
					return [s + a + a[++b] + a[++j], a, i, b, j, s];
				}
				function aliasReceiverMid(a, i, b, s) {
					a = a[++i];
					return [s + a + a[++a] + a[++b], a, i, b, s];
				}
				function aliasSharedCounter(a, i, b, s) {
					return [s + a[++i] + a[++i] + a[++i], i, s];
				}
				function aliasAccIsCounter(a, i, b, s) {
					i = i + a[++i] + a[++b] + a[++s];
					return [i, b, s];
				}
				function aliasAccIsReceiver(a, i, b, s) {
					a = s + a[++i] + a[++b] + a[++s];
					return [a, i, b, s];
				}
				function aliasDstIsCounter(a, i, b, s) {
					let r = s + a[++i];
					let t1 = a[++b];
					r = r + t1;
					b = r + a[++s];
					return [r, i, b, s];
				}

				const packed = [];
				for (let k = 0; k < 32; k++) packed.push(k + 0.5);
				const packedIntAt1 = [];
				for (let k = 0; k < 32; k++) packedIntAt1.push(k === 1 ? 1 : k + 0.5);

				const out = [];
				for (let iter = 0; iter < 5; iter++) {
					out.push(unrollNormal(packed, iter, iter + 1, 10));
					out.push(aliasReceiverFirst(packed, 0, 1, 10));
					out.push(aliasReceiverMid(packedIntAt1, 0, 2, 10));
					out.push(aliasSharedCounter(packed, iter, 0, 1.25));
					out.push(aliasAccIsCounter(packed, 0, 1, 2));
					out.push(aliasAccIsReceiver(packed, 0, 1, 2));
					out.push(aliasDstIsCounter(packed, 0, 1, 2));
				}
				// Edge cases: out-of-bounds, fractional counter, -0, null throw.
				out.push(unrollNormal(packed, 29, 30, 0));
				out.push(unrollNormal(packed, 0.5, 1, -0));
				try {
					unrollNormal(null, 0, 1, 2);
				} catch (e) {
					out.push(e.name);
				}
				return out;
			})()`,
		},
		{
			name: "IncGetIndex_PostIncGetIndex_StorageKinds",
			src: `(function() {
				function pre3(a, i, b, s) {
					let j = b + 1;
					return [s + a[++i] + a[++b] + a[++j], i, b, j];
				}
				function postMask(a, i, s) {
					const x = a[i++] & 15;
					const y = a[i++] >> 1;
					s = s + x + y;
					return [s, i, x, y];
				}
				function postAlias(a, i) {
					a = a[i++] & 7;
					return [a, i];
				}
				const packedNums = [1.5, 2.5, 3.5, 4.5, 5.5, 6.5, 7.5];
				const packedInts = [10, 20, 30, 40, 50, 60, 70];
				const unpacked = [1, "2", { valueOf() { return 3; } }, , 5, 6, 7];
				const f64 = new Float64Array([1.25, 2.5, 3.75, 5.0, 6.25, 7.5]);
				const i32 = new Int32Array([11, 22, 33, 44, 55, 66]);
				const u8 = new Uint8Array([3, 7, 15, 31, 63, 127]);
				const plain = { 0: 1, 1: 2, 2: 3, 3: 4, 4: 5, 5: 6 };

				const out = [];
				for (const arr of [packedNums, packedInts, unpacked, f64, i32, u8, plain, "abcdefg"]) {
					for (let iter = 0; iter < 3; iter++) {
						out.push(pre3(arr, 0, 1, iter));
						out.push(postMask(arr, 0, iter));
						out.push(postAlias(arr, iter));
					}
				}
				return out;
			})()`,
		},
		{
			name: "GetIndexInt_Add",
			src: `(function() {
				function add(a, sum) {
					sum += a[0];
					sum = a[1] + sum;
					return sum;
				}
				const a = [];
				a[0] = 1;
				a[1] = 2.5;
				const out = [add(a, 3), add(a, "x")];
				a[1] = "y";
				out.push(add(a, 3));
				return out;
			})()`,
		},
		{
			name: "CompoundIndexUpdate_And_BitOps",
			src: `(function() {
				function updVar(a, i, b) {
					a[i] += b;
					a[i] += 1;
					++a[i];
					--a[i];
					return [a[i], i, b];
				}
				function updConst(a, b) {
					a[0] += b;
					a[1] += 2;
					++a[2];
					return [a[0], a[1], a[2]];
				}
				function updAlias(a, i, b) {
					i = (a[i] += i);
					a = (a[0] += b);
					return [a, i];
				}
				function bitPostIncStore(a, i, b) {
					a[i++] = b & 255;
					a[i++] = i & 255;
					const shifted = (a[0] & 255) << 2;
					const added = (a[1] & 255) + b;
					return [i, shifted, added];
				}
				const pNums = [1.5, 2.5, 3.5, 4.5];
				const pInts = [1, 2, 3, 2147483647];
				const unpacked = [10, "x", , 40];
				const ta = new Int32Array([5, 6, 7, 8]);
				const fta = new Float64Array([0.5, 1.5, 2.5, 3.5]);

				const out = [];
				for (let iter = 0; iter < 4; iter++) {
					out.push(updVar(pNums, iter % 4, 2.25));
					out.push(updVar(pInts, iter % 4, 1));
					out.push(updVar(unpacked, iter % 4, 1));
					out.push(updVar(ta, iter % 4, 3));
					out.push(updVar(fta, iter % 4, -0));
					out.push(updConst(pNums, iter));
					out.push(updConst(pInts, iter));
					out.push(updConst(ta, iter));
					out.push(bitPostIncStore(pNums, 0, iter * 13 + 7));
					out.push(bitPostIncStore(pInts, 0, iter * 17 + 9));
					out.push(bitPostIncStore(ta, 0, iter * 19 + 11));
				}
				out.push(updAlias([1, 2, 3], 1, 5));
				out.push(updAlias([1.5, 2.5, 3.5], 0, 2.5));
				out.push(pNums, pInts, unpacked, ta, fta);
				return out;
			})()`,
		},
		{
			name: "GetPropChain_GetPropAdd_And_ObjectCloneSpread",
			src: `(function() {
				function chainAlias(a) {
					a = a.next.next.v;
					return a;
				}
				function propAddAlias(a, b) {
					a.x += b;
					a.x += 1;
					a.x++;
					a = (a.x += b);
					return a;
				}
				function cloneSelf(a) {
					a = { ...a };
					return a;
				}
				function cloneInQuiet(a, m) {
					// Map.prototype.get enters execQuiet, then { ...a } runs in execQuiet.
					const k = m.get("k");
					a = { ...a };
					const b = { ...a, z: k };
					return [a, b];
				}
				function cloneMulti(a, b) {
					const c = { ...a, ...b };
					a = { ...a };
					return [a, c];
				}

				const proto = { v: 99, p: 7 };
				const leaf1 = Object.create(proto);
				leaf1.v = 11;
				const leaf2 = Object.create(proto);
				const o1 = { next: { next: leaf1 }, x: 1, y: 2 };
				const o2 = { next: { next: leaf2 }, x: 10, z: 3 };
				const o3 = { a: 1, b: 2, c: 3 };
				const m = new Map([["k", 42]]);

				const out = [];
				for (let iter = 0; iter < 5; iter++) {
					out.push(chainAlias(o1));
					out.push(chainAlias(o2));
					out.push(propAddAlias({ x: iter, y: 1 }, 2.5));
					out.push(propAddAlias({ a: 0, x: iter }, 3));
					out.push(cloneSelf(o3));
					out.push(cloneInQuiet(o3, m));
					out.push(cloneMulti(o3, { b: iter, d: 9 }));
				}
				// Spread of primitives / null / undefined / getters.
				out.push(cloneSelf(null), cloneSelf(undefined), cloneSelf(123), cloneSelf("hi"));
				const withGetter = { a: 1, get b() { return 20; } };
				out.push(cloneSelf(withGetter));
				try {
					chainAlias({ next: null });
				} catch (e) {
					out.push(e.name);
				}
				return out;
			})()`,
		},
		{
			name: "BitAndShlAdd",
			src: `(() => {
				function right(y, s) { s += (y & 7) << 1; return s; }
				function left(y) { y = ((y & 7) << 1) + y; return y; }
				function keepShift(y, s) { y &= 7; y <<= 1; s += y; return [s, y]; }
				function keepBoth(y, s, z) { y &= 7; z = y << 1; s += z; return [s, y, z]; }
				function addMask(y) { y &= 7; y += y << 1; return y; }
				function double(y, s) { s = (y & 7) << 1; s += s; return s; }
				function keepMask(y, s) { y &= 7; s += y << 1; return [s, y]; }
				function shiftIntoSum(y, s) { y &= 7; s = (y << 1) + s; return [s, y]; }
				const out = [];
				for (const y of [13, { valueOf() { return 5; } }]) {
					out.push(left(y), addMask(y), double(y, 10));
					for (const s of [10, "sum"]) {
						out.push(right(y, s), keepShift(y, s), keepBoth(y, s, 0), keepMask(y, s), shiftIntoSum(y, s));
					}
				}
				return out;
			})()`,
		},
		{
			name: "ArithmeticStores",
			src: `(function() {
				function store(a, i, b, s) {
					a[i] = (b * s + i) * b;
					const x = a[i];
					a[i] = s - b * i;
					const y = a[i];
					a[i] = s + b * i;
					const z = a[i];
					a[i] = b * s;
					a[0] = s; a[1] = b;
					return [x, y, z, a, (b >> 1) + (s >> 2), (s >> 1) + (b >> 2)];
				}
				const out = [];
				for (const b of [3, 5.5, { valueOf() { return 5; } }, "2"]) {
					out.push(store([1.5, 2.5, 3.5], 2, b, 4), store([0, 0, 0], 2, b, "8"));
				}
				return out;
			})()`,
		},
		{
			name: "CallsAndBranches",
			src: `(function() {
				function Box(x) { this.x = x; }
				Box.prototype.read = function() { return this.x; };
				function add(x, y) { return x + y; }
				function run(o, s) {
					if (!(o instanceof Box)) return s;
					s += o.read();
					s += add(1, 2);
					add(3, 4);
					if (o instanceof Box) s += o.x;
					return s;
				}
				const loop = (function() {
					const n = 4;
					return function() {
						let s = n;
						for (let i = 0; i < n; i++) {
							s += i;
							if (false) { with ({}) {} }
						}
						for (let i = 0; i <= n; i++) {
							s += i;
							if (false) { with ({}) {} }
						}
						return s;
					};
				})();
				return [loop(), run(new Box(1), 0), run(new Box(2), 1), run({}, 3), run(new Box("a"), "s")];
			})()`,
		},
		{
			name: "LoadsAndUpdates",
			src: `(function() {
				globalThis.fusionNumber = 7;
				function args(i, start) {
					let s = start;
					s += arguments.length;
					s += arguments[0];
					s += arguments[i];
					return s;
				}
				function update(a, i, s) {
					s += a.length;
					s += i * 3;
					s += i & 7;
					s += i >> 1;
					s += i << 1;
					s += a[i + i];
					let p = i * s; s += p;
					for (const v of a) s += v;
					s += fusionNumber;
					a[i] -= s; a[i] -= 2; a[0] -= s; a[0] -= 2; --a[1];
					a[i] = s & 7;
					s += a[i++] >> 1;
					s += a[i++] & 7;
					return [a, i, s];
				}
				let k = 0;
				function loops(s) {
					for (let i = 0; i < 5; i += 2) s += i;
					for (let i = 6; i > 0; i -= 2) s += i;
					for (let i = 4; i > 0; --i) s += i;
					let j = 0;
					do { s += j; } while (j++ < 4);
					do { s += j; } while (j-- > 0);
					while (j < 3) { j++; ++k; }
					while (j > 0) { j--; --k; }
					s += j + k;
					return s;
				}
				return [args(1, 4), args(0, "s"), update([1,2,3], 0, 2), update([1,"2",3], 1, "s"), loops(1)];
			})()`,
		},
		{
			name: "MulAdd_Numbers_BigInts_Aliased",
			src: `(function() {
				function ma1(a, b, s) {
					a = a * b + a;
					b = a * b + b;
					s = a * b + s;
					return [a, b, s];
				}
				const out = [];
				for (let iter = 0; iter < 4; iter++) {
					out.push(ma1(iter + 1.5, 2.5, 0.25));
					out.push(ma1(BigInt(iter + 3), 5n, 7n));
					out.push(ma1(2, 3, "x"));
				}
				out.push(ma1(0, -0, -0));
				return out;
			})()`,
		},
		{
			name: "LeafKind_And_ReturnedProperty",
			src: `(function() {
				globalThis.__fusionG1 = 5;
				globalThis.__fusionG2 = 12;
				globalThis.__fusionObj = { tag: 7 };

				let up = 0;
				function leafConst() { return 123; }
				function leafParam(a, b) { return b; }
				function leafStep() { ++up; }
				function leafAdd(a, b) { return a + b; }
				function leafSub(a, b) { return a - b; }
				function leafMul(a, b) { return a * b; }
				function leafParamProp(a) { return a.x; }
				function leafThisLen() { return this.arr.length; }
				function leafThisIdx(i) { return this.arr[i]; }
				function leafCmp(a, b) { return a.x < b.x; }
				function leafSetGlobal() { this.v = __fusionG1; }
				function leafBitGlobal() { this.v = this.v | __fusionG1; }
				function leafSetConst() { this.v = 99; }
				function leafBitOrEq() { return (this.v & __fusionG1) !== 0 || this.v === __fusionG2; }
				function leafCmpGlobalProp() { return this.v === __fusionObj.tag; }
				function leafSelect() { return this.v === __fusionObj.tag ? this.a : this.b; }
				function retProp() { return this.p; }

				const proto = { x: 77, p: 88 };
				const own1 = { x: 10, p: 11, v: 4, a: "yes", b: "no" };
				const own2 = { y: 1, x: 20, p: 22, v: 7, a: "eq", b: "ne" };
				const inh = Object.create(proto);
				const boxNums = { arr: [1.5, 2.5, 3.5] };
				const boxInts = { arr: [10, 20, 30] };
				const boxUnp = { arr: [1, "two", 3] };

				const out = [];
				for (let iter = 0; iter < 5; iter++) {
					let a = iter + 1;
					a = leafConst();
					a = leafParam(a, iter + 2);
					leafStep();
					a = leafAdd(a, a);
					a = leafSub(a, iter);
					a = leafMul(a, 2);
					const p1 = leafParamProp(own1);
					const p2 = leafParamProp(inh);
					const l1 = leafThisLen.call(boxNums);
					const i1 = leafThisIdx.call(boxNums, iter % 3);
					const i2 = leafThisIdx.call(boxInts, iter % 3);
					const i3 = leafThisIdx.call(boxUnp, iter % 3);
					const c1 = leafCmp(own1, own2);
					const c2 = leafCmp(own2, own1);

					const target = { v: iter, a: "A" + iter, b: "B" + iter };
					leafSetGlobal.call(target);
					const afterSetG = target.v;
					target.v = iter * 3;
					leafBitGlobal.call(target);
					const afterBitG = target.v;
					const bOrE1 = leafBitOrEq.call({ v: 12 });
					const bOrE2 = leafBitOrEq.call({ v: 2 });
					const cmpG1 = leafCmpGlobalProp.call(own2);
					const cmpG2 = leafCmpGlobalProp.call(own1);
					const sel1 = leafSelect.call(own2);
					const sel2 = leafSelect.call(own1);
					leafSetConst.call(target);

					const rOwn1 = retProp.call(own1);
					const rOwn2 = retProp.call(own2);
					const rInh = retProp.call(inh);

					out.push([a, up, p1, p2, l1, i1, i2, i3, c1, c2, afterSetG, afterBitG, target.v, bOrE1, bOrE2, cmpG1, cmpG2, sel1, sel2, rOwn1, rOwn2, rInh]);
				}
				// Edge cases: missing args, non-numbers, non-object this, mutated proto.
				out.push(leafAdd(1), leafAdd("a", "b"), leafParam(1), leafParamProp(own2));
				proto.p = 999;
				out.push(retProp.call(inh));
				try {
					retProp.call(null);
				} catch (e) {
					out.push(e.name);
				}
				delete globalThis.__fusionG1;
				delete globalThis.__fusionG2;
				delete globalThis.__fusionObj;
				return out;
			})()`,
		},
		{
			name: "SimpleCtor_ForwardCtor_And_AfterSimpleNew",
			src: `(function() {
				function Pt(x, y) {
					this.x = x;
					this.y = y;
				}
				function PtDefault(x, y) {
					this.x = x || 10;
					this.y = y || 20;
					this.tag = "pt";
				}
				function Pair(a, b) {
					this.a = a;
					this.b = b;
				}
				function makeNested(a, b) {
					return new Pair(new Pt(a, b), new PtDefault(b, a));
				}
				function FwdSimple() {
					this.init.apply(this, arguments);
				}
				FwdSimple.prototype.init = function(x, y) {
					this.x = x;
					this.y = y;
				};
				function FwdGeneral() {
					this.init.apply(this, arguments);
				}
				FwdGeneral.prototype.init = function(x, y) {
					this.sum = x + y;
					this.diff = x - y;
				};

				const out = [];
				for (let iter = 0; iter < 5; iter++) {
					out.push(new Pt(iter, iter + 1));
					out.push(new Pt(iter));
					out.push(new PtDefault(0, iter));
					out.push(makeNested(iter, iter * 2));
					out.push(new FwdSimple(iter, iter + 10));
					out.push(new FwdGeneral(iter, iter + 10));
				}
				// Mutate prototype with a setter to ensure SimpleCtor deopts properly.
				let setterCalls = 0;
				Object.defineProperty(Pt.prototype, "x", {
					set(v) { setterCalls += v; },
					configurable: true,
				});
				out.push(new Pt(7, 8), setterCalls);

				// Mutate ForwardCtor target method.
				FwdSimple.prototype.init = function(x, y) {
					this.swapped = y * 100 + x;
				};
				out.push(new FwdSimple(3, 4));
				return out;
			})()`,
		},
		{
			name: "OpMulSub_Numbers_And_BigInts",
			src: `(function() {
				function mulSub(a, b, c) {
					return c - a * b;
				}
				const out = [];
				// Numbers: ints, floats, negative zero, NaN, Infinity.
				out.push(
					mulSub(3, 4, 20),
					mulSub(1.5, 2.5, 10.25),
					mulSub(-3, 7, 5),
					mulSub(0, -1, 0),
					mulSub(NaN, 2, 10),
					mulSub(Infinity, 2, 10),
					mulSub(2, 3, Infinity),
				);
				// BigInts: small (int64) and large (>64-bit).
				out.push(
					String(mulSub(3n, 4n, 20n)),
					String(mulSub(-5n, 7n, 2n)),
					String(mulSub(1n << 70n, 3n, 1n << 72n)),
					String(mulSub(100000000000000000000n, 200000000000000000000n, 5n)),
				);
				// Mixed number/BigInt throws TypeError.
				try {
					mulSub(2n, 3n, 10);
				} catch (e) {
					out.push(e.name);
				}
				try {
					mulSub(2, 3, 10n);
				} catch (e) {
					out.push(e.name);
				}
				return out;
			})()`,
		},
		{
			name: "OpGetLength_AllKinds_And_ICs",
			src: `(function() {
				function getLen(x) { return x.length; }
				const arr = [1, 2, 3, 4];
				const ascii = "hello";
				const nonAscii = "héllo\u{1F600}";
				const i32 = new Int32Array(7);
				const u8 = new Uint8Array(11);
				const shapes = [
					{ length: 10 },
					{ a: 1, length: 20 },
					{ b: 1, length: 30 },
					{ c: 1, length: 40 },
					{ d: 1, length: 50 },
					{ e: 1, length: 60 },
					{ f: 1, length: 70 },
					{ g: 1, length: 80 },
					{ h: 1, length: 90 },
					{ i: 1, length: 100 },
				];
				const withGetter = { get length() { return 777; } };
				const out = [];
				for (let iter = 0; iter < 3; iter++) {
					out.push(getLen(arr), getLen(ascii), getLen(nonAscii), getLen(i32), getLen(u8), getLen(withGetter));
					for (const s of shapes) {
						out.push(getLen(s));
					}
				}
				return out;
			})()`,
		},
		{
			name: "OpMulAdd_OpMulSub_Coercion_SideEffects",
			src: `(function() {
				function mulAdd(a, b, c) { return a * b + c; }
				function mulAddRight(a, b, c) { return c + a * b; }
				function mulSub(a, b, c) { return c - a * b; }
				const log = [];
				const mk = (tag, val) => ({ valueOf() { log.push(tag); return val; } });
				const out = [];
				for (let i = 0; i < 3; i++) {
					out.push(mulAdd(mk("a", 2), mk("b", 3), mk("c", 4)));
					out.push(mulAddRight(mk("d", 5), mk("e", 6), mk("f", 7)));
					out.push(mulSub(mk("g", 2), mk("h", 4), mk("i", 20)));
					out.push(mulAdd(2, 3, "x"));
					out.push(mulAdd(100000000000000000000n, 3n, 5n));
					out.push(mulSub(100000000000000000000n, 2n, 500000000000000000000n));
				}
				return [out, log];
			})()`,
		},
		{
			name: "ReturnedProperty_Own_Proto_Overflow",
			src: `(function() {
				function getX() { return this.x; }
				const proto = { x: 42 };
				const inherited = Object.create(proto);
				const ownObjs = [
					{ x: 1 },
					{ a: 0, x: 2 },
					{ b: 0, x: 3 },
					{ c: 0, x: 4 },
					{ d: 0, x: 5 },
					{ e: 0, x: 6 },
					{ f: 0, x: 7 },
					{ g: 0, x: 8 },
					{ h: 0, x: 9 },
					{ i: 0, x: 10 },
				];
				const out = [];
				for (let iter = 0; iter < 3; iter++) {
					out.push(getX.call(inherited));
					for (const o of ownObjs) {
						out.push(getX.call(o));
					}
				}
				// Mutate prototype to invalidate ProtoEpoch.
				proto.x = 99;
				out.push(getX.call(inherited));
				Object.defineProperty(proto, "x", { get() { return 123; } });
				out.push(getX.call(inherited));
				return out;
			})()`,
		},
		{
			name: "LeafKind_AllVariants",
			src: `(function() {
				let counter = 10;
				globalThis.__leafG1 = 3;
				globalThis.__leafG2 = 16;
				globalThis.__leafObj = { limit: 7 };
				function retConst() { return 42; }
				function retParam(a, b) { return b; }
				function stepUp() { counter += 2; }
				function addNum(a, b) { return a + b; }
				function subNum(a, b) { return a - b; }
				function mulNum(a, b) { return a * b; }
				function paramProp(o) { return o.v; }
				function isArr(x) { return x instanceof Array; }
				function thisPropLen() { return this.items.length; }
				function thisPropIdx(i) { return this.items[i]; }
				function thisPropSetG() { this.flag = __leafG1; }
				function thisPropBitG() { this.bits = this.bits | __leafG1; }
				function thisPropSetC() { this.tag = 55; }
				function thisPropBitOrEq() { return (this.bits & __leafG1) !== 0 || this.bits === __leafG2; }
				function thisPropCmpG() { return this.val === __leafObj.limit; }
				function thisPropSel() { return this.val === __leafObj.limit ? this.left : this.right; }

				const proto = { v: 99 };
				const inh = Object.create(proto);
				const recv = {
					items: [10, "twenty", 30],
					flag: 0,
					bits: 4,
					tag: 0,
					val: 7,
					left: "L",
					right: "R",
				};
				const out = [];
				for (let iter = 0; iter < 4; iter++) {
					stepUp();
					thisPropSetG.call(recv);
					thisPropBitG.call(recv);
					thisPropSetC.call(recv);
					out.push(
						retConst(),
						retParam(1, 2),
						retParam(1),
						counter,
						addNum(3, 4),
						subNum(10, 3),
						mulNum(6, 7),
						paramProp({ v: iter }),
						paramProp(inh),
						isArr([1]),
						isArr({}),
						thisPropLen.call(recv),
						thisPropIdx.call(recv, 1),
						recv.flag,
						recv.bits,
						recv.tag,
						thisPropBitOrEq.call(recv),
						thisPropCmpG.call(recv),
						thisPropSel.call(recv)
					);
					recv.val = iter;
				}
				return out;
			})()`,
		},
		{
			name: "SimpleCtor_ForwardCtor_SimpleNewWrapper_AfterSimpleNew",
			src: `(function() {
				function Vec(x, y) { this.x = x; this.y = y; }
				globalThis.__DiffVec = Vec;
				function makeVec(a, b) { return new __DiffVec(a, b); }
				function makeVecSwap(a, b) { return new __DiffVec(b, a); }
				function Box(a, b) { this.a = a; this.b = b; }
				function Fwd() { this.init.apply(this, arguments); }
				Fwd.prototype.init = function(x, y) { this.x = x; this.y = y; };
				function chainNew(x, y) {
					return new Box(new Vec(x, y), new Fwd(y, x));
				}
				const out = [];
				for (let i = 0; i < 4; i++) {
					out.push(makeVec(i, i + 1), makeVec(i), makeVecSwap(i, i + 2), chainNew(i, i * 2));
				}
				// Prototype setter invalidates SimpleCtor fast path.
				let setCalls = 0;
				Object.defineProperty(Vec.prototype, "x", {
					set(v) { setCalls += v; },
					configurable: true,
				});
				out.push(makeVec(5, 6), chainNew(3, 4), setCalls);
				delete Vec.prototype.x;
				out.push(makeVec(7, 8));
				return out;
			})()`,
		},
		{
			name: "DateNow_QuietFastPath",
			src: `(function() {
				const out = [];
				let prev = Date.now();
				for (let i = 0; i < 4; i++) {
					const t = Date.now();
					out.push(typeof t === "number", Number.isInteger(t), t > 0, t <= 8.64e15, t >= prev);
					prev = t;
				}
				return out;
			})()`,
		},
		{
			name: "Closures_TryCatchFinally_Generators_TailCalls_Jumps",
			src: `(function() {
				"use strict";
				function makeCounter(start) {
					let n = start;
					return {
						inc(d) { n += d; return n; },
						get() { return n; },
					};
				}
				function* gen(limit) {
					for (let i = 0; i < limit; i++) {
						yield i * 2;
					}
					return limit;
				}
				function tailSum(n, acc) {
					if (n === 0) return acc;
					return tailSum(n - 1, acc + n);
				}
				function jumps(v) {
					const a = v ?? "nullish";
					const b = v === undefined ? "undef" : "def";
					const c = v === null ? "null" : (v === true ? "true" : (v === false ? "false" : "other"));
					const d = v === 3 ? "three" : (v !== 2.5 ? "not2.5" : "2.5");
					return [a, b, c, d];
				}
				function withFinally(throwIt) {
					const log = [];
					try {
						log.push("try");
						if (throwIt) throw new RangeError("boom");
						return ["ok", log];
					} catch (e) {
						log.push(e.name);
						return ["caught", log];
					} finally {
						log.push("finally");
					}
				}
				const c = makeCounter(5);
				const g = gen(3);
				const gOut = [];
				for (let step = g.next(); !step.done; step = g.next()) {
					gOut.push(step.value);
				}
				return [
					c.inc(3), c.inc(4), c.get(),
					gOut,
					tailSum(20, 0),
					jumps(undefined), jumps(null), jumps(true), jumps(false), jumps(3), jumps(2.5), jumps(0),
					withFinally(false), withFinally(true),
				];
			})()`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cxFast := newDiffContextTier(t, engine.ExecTierDefault)
			cxQuiet := newDiffContextTier(t, engine.ExecTierQuiet)
			cxRef := newSlowRefContext(t)
			cxUnopt := newSlowRefContext(t)
			assertFusionDiff(t, cxFast, cxQuiet, cxRef, cxUnopt, tc.src)
		})
	}
}

// The compiler normally follows OpGetGlobalOrUndef with typeof.
func TestFusionDifferentialGlobalOrUndef(t *testing.T) {
	prog, err := parser.ParseScript(`{ let sum = 1; sum += Infinity; sum; }`, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	f, err := compiler.CompileScript(nil, prog, "global.js")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for pc, in := range f.Code {
		if in.Op == bytecode.OpGetGlobal && in.FuseNext() {
			f.Code[pc].Op = bytecode.OpGetGlobalOrUndef
			found = true
		}
	}
	if !found {
		t.Fatal("missing fused global read")
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	run := func(cx *engine.ExecutionContext, fn *bytecode.Func) string {
		v, _, err := engine.BindScriptFunc(cx, fn).ScriptEvaluation()
		return snapshotOutcomeWithStack(cx, v, err)
	}
	want := run(newSlowRefContext(t), engine.UnfuseFunc(f))
	for _, tier := range []uint8{engine.ExecTierDefault, engine.ExecTierQuiet} {
		if got := run(newDiffContextTier(t, tier), f); got != want {
			t.Errorf("tier %d: got %s, want %s", tier, got, want)
		}
	}
}

func TestUnfuseFuncStripsFusionsAndShortcuts(t *testing.T) {
	src := `
		function unroll(a, i, j, k, s) { return s + a[++i] + a[++j] + a[++k]; }
		function post(a, i) { return a[i++] & 7; }
		function chain(o) { return o.a.b; }
		function propAdd(o, x) { o.x += x; return o.x; }
		function mulAdd(a, b, c) { return a * b + c; }
		function mulSub(a, b, c) { return c - a * b; }
		function clone(a) { return { ...a }; }
		function leaf(a, b) { return a + b; }
		function retProp() { return this.x; }
		function Simple(x, y) { this.x = x; this.y = y; }
		function Fwd() { this.init.apply(this, arguments); }
		Fwd.prototype.init = function(x) { this.x = x; };
		({ unroll, post, chain, propAdd, mulAdd, mulSub, clone, leaf, retProp, Simple, Fwd });
	`
	u, err := engine.ParseUnboundScript(nil, "strip.js", src)
	if err != nil {
		t.Fatal(err)
	}
	cxFast := newDiffContext(t)
	cxRef := newDiffContext(t)
	sFast := cxFast.BindScript(u)
	sRef, err := engine.BindUnfusedScript(cxRef, u)
	if err != nil {
		t.Fatal(err)
	}
	vFast, _, err := sFast.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	vRef, _, err := sRef.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}

	// Verify the reference functions have no fusion flags, fused opcodes, or FuncProto shortcuts.
	cxRef.Run(func() {
		o := vRef.Object()
		for _, name := range []string{"unroll", "post", "chain", "propAdd", "mulAdd", "mulSub", "clone", "leaf", "retProp", "Simple", "Fwd"} {
			fv := cxRef.Get(o, heap.NamedKey(cxRef.Intern(wtf8.String(name))))
			fp := heap.ObjectFn(fv.Object()).Code()
			if err := fp.Func.Validate(); err != nil {
				t.Errorf("%s: unfused Validate failed: %v", name, err)
			}
			for pc, in := range fp.Code() {
				if in.FuseNext() || in.FuseCompound() || in.Flags&bytecode.FlagUnrollIncGetIndex != 0 {
					t.Errorf("%s[%d]: fusion flag remained set: %+v", name, pc, in)
				}
				switch in.Op {
				case bytecode.OpGetPropChain, bytecode.OpGetPropAdd, bytecode.OpIncGetIndex, bytecode.OpPostIncGetIndex, bytecode.OpMulAdd, bytecode.OpMulSub:
					t.Errorf("%s[%d]: fused opcode %v was not demoted", name, pc, in.Op)
				}
			}
			if fp.LeafKind() != heap.LeafNone || fp.ReturnedProperty() != nil || fp.SimpleCtor() != nil || fp.ForwardCtor() != nil || fp.SimpleNewWrapper() != nil {
				t.Errorf("%s: shortcuts remained enabled: LeafKind=%v ReturnedProperty=%v SimpleCtor=%v ForwardCtor=%v SimpleNewWrapper=%v",
					name, fp.LeafKind(), fp.ReturnedProperty() != nil, fp.SimpleCtor() != nil, fp.ForwardCtor() != nil, fp.SimpleNewWrapper() != nil)
			}
			if name == "mulSub" {
				var hasMul bool
				for _, in := range fp.Code() {
					if in.Op == bytecode.OpMul {
						hasMul = true
					}
				}
				if !hasMul {
					t.Error("expected unfused mulSub to contain OpMul")
				}
			}
		}
	})

	// Verify the normal build actually has the expected shortcuts so the differential is meaningful.
	cxFast.Run(func() {
		o := vFast.Object()
		getFP := func(name string) *heap.FuncProto {
			fp := heap.ObjectFn(cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String(name)))).Object()).Code()
			fp.Prepare()
			return fp
		}
		if getFP("leaf").LeafKind() == heap.LeafNone {
			t.Error("expected leaf to have LeafKind != LeafNone")
		}
		if getFP("retProp").ReturnedProperty() == nil {
			t.Error("expected retProp to have ReturnedProperty != nil")
		}
		if getFP("Simple").SimpleCtor() == nil {
			t.Error("expected Simple to have SimpleCtor != nil")
		}
		if getFP("Fwd").ForwardCtor() == nil {
			t.Error("expected Fwd to have ForwardCtor != nil")
		}
		var hasCloneFuse, hasUnrollFlag bool
		for _, in := range getFP("clone").Code() {
			if in.Op == bytecode.OpNewObject && in.FuseNext() {
				hasCloneFuse = true
			}
		}
		if !hasCloneFuse {
			t.Error("expected clone to have OpNewObject with FuseNext=true")
		}
		for _, in := range getFP("unroll").Code() {
			if in.Op == bytecode.OpIncGetIndex && in.Flags&bytecode.FlagUnrollIncGetIndex != 0 {
				hasUnrollFlag = true
			}
		}
		if !hasUnrollFlag {
			t.Error("expected unroll to have OpIncGetIndex with FlagUnrollIncGetIndex set")
		}
		var hasMulSub bool
		for _, in := range getFP("mulSub").Code() {
			if in.Op == bytecode.OpMulSub {
				hasMulSub = true
			}
		}
		if !hasMulSub {
			t.Error("expected mulSub to have OpMulSub")
		}
	})
}

const fusionTemplates = 29

// buildFuzzedFusionProgram deterministically synthesizes a small JS test program from data
// using a tiny 4-variable pool (a, b, i, s) so registers aggressively alias receivers, keys,
// accumulators, and assignment targets across all storage kinds and fusion/shortcut patterns.
func buildFuzzedFusionProgram(data []byte) string {
	pos := 0
	nextByte := func() byte {
		if len(data) == 0 {
			return 0
		}
		b := data[pos%len(data)]
		pos++
		return b
	}
	vars := [4]string{"a", "b", "i", "s"}
	pickVar := func() string { return vars[nextByte()&3] }
	pickInit := func(kind byte) string {
		switch kind % 10 {
		case 0:
			return `[0.5, 1.5, 2.5, 3.5, 4.5, 5.5, 6.5, 7.5]` // PackedNums
		case 1:
			return `[0, 1, 2, 3, 4, 5, 6, 7]` // PackedInts
		case 2:
			return `[1, "2", { x: 3 }, , 5, 6, 7, 8]` // Unpacked + hole
		case 3:
			return `new Float64Array([0.5, 1.5, 2.5, 3.5, 4.5, 5.5])` // TypedArray float
		case 4:
			return `new Int32Array([0, 1, 2, 3, 4, 5])` // TypedArray int
		case 5:
			return `{ x: 1, y: 2, next: { x: 3, y: 4, next: { x: 5, y: 6 } } }` // Plain nested object
		case 6:
			return `Object.assign(Object.create(proto), { y: 2 })` // Prototype-inheriting object
		case 8:
			return `{ valueOf() { return 5; } }`
		case 9:
			return `"str"`
		default:
			return `2` // Number (triggers non-object fallback / aliasing)
		}
	}

	var body strings.Builder
	nStmts := 2 + int(nextByte()%6)
	for range nStmts {
		op := nextByte() % fusionTemplates
		v0, v1, v2, v3 := pickVar(), pickVar(), pickVar(), pickVar()
		switch op {
		case 0:
			// 3x OpIncGetIndex + OpGetIndex + OpAdd candidate with arbitrary aliasing.
			fmt.Fprintf(&body, "  %s = %s + %s[++%s] + %s[++%s] + %s[++%s];\n",
				v0, v1, v2, v3, v2, pickVar(), v2, pickVar())
		case 1:
			// Receiver overwritten right before 3x OpIncGetIndex chain.
			fmt.Fprintf(&body, "  %s = %s[++%s];\n  %s = %s + %s + %s[++%s] + %s[++%s];\n",
				v0, v0, v1, v2, v3, v0, v0, pickVar(), v0, pickVar())
		case 2:
			// Prefix / postfix increment index reads with bitwise ops.
			fmt.Fprintf(&body, "  %s = (%s[%s++] & 7) + (%s[++%s] >> 1);\n",
				v0, v1, v2, v1, v3)
		case 3:
			// Compound index update (variable key).
			fmt.Fprintf(&body, "  %s = (%s[%s] += %s);\n", v0, v1, v2, v3)
		case 4:
			// Compound index update (constant key + ++).
			fmt.Fprintf(&body, "  %s[0] += %s; ++%s[1];\n", v0, v1, v0)
		case 5:
			// PostInc + BitAndK + SetIndex triple.
			fmt.Fprintf(&body, "  %s[%s++] = %s & 255;\n", v0, v1, v2)
		case 6:
			// BitAndK + ShlK + Add pair.
			fmt.Fprintf(&body, "  %s = ((%s[%s] & 15) << 1) + %s;\n", v0, v1, v2, v3)
		case 7:
			// OpGetPropChain.
			fmt.Fprintf(&body, "  %s = %s.next.x;\n", v0, v1)
		case 8:
			// OpGetPropAdd.
			fmt.Fprintf(&body, "  %s = (%s.x += %s); %s.x++;\n", v0, v1, v2, v1)
		case 9:
			// OpNewObject + OpCopyProps (including self-cloning a = { ...a }).
			fmt.Fprintf(&body, "  %s = { ...%s };\n", v0, v1)
		case 10:
			// OpMulAdd.
			fmt.Fprintf(&body, "  %s = %s * %s + %s;\n", v0, v1, v2, v3)
		case 11:
			// LeafKind + ReturnedProperty calls.
			fmt.Fprintf(&body, "  %s = leafAdd(%s, %s); %s = retX.call(%s);\n", v0, v1, v2, v3, v1)
		case 12:
			// SimpleCtor + ForwardCtor + afterSimpleNew.
			fmt.Fprintf(&body, "  %s = new Pair(new Pt(%s, %s), new Fwd(%s, %s));\n", v0, v1, v2, v2, v3)
		case 13:
			// Quiet exec entry followed by object clone spread.
			fmt.Fprintf(&body, "  %s = qMap.get(%s); %s = { ...%s };\n", v0, v1, v2, v3)
		case 14:
			fmt.Fprintf(&body, "  %s += (%s & 7) << 1;\n", v0, v1)
		case 15:
			fmt.Fprintf(&body, "  %s &= 7; %s = %s << 1; %s += %s;\n", v0, v1, v0, v2, v1)
		case 16:
			fmt.Fprintf(&body, "  %s &= 7; %s += %s << 1;\n", v0, v1, v0)
		case 17:
			fmt.Fprintf(&body, "  %s = (%s >> 1) + (%s >> 2);\n", v0, v1, v2)
		case 18:
			fmt.Fprintf(&body, "  %s[%s] = (%s * %s + %s) * %s;\n", v0, v1, v2, v3, pickVar(), pickVar())
		case 19:
			fmt.Fprintf(&body, "  %s[%s] = %s - %s * %s;\n", v0, v1, v2, v3, pickVar())
		case 20:
			fmt.Fprintf(&body, "  %s[0] = %s; %s[1] = %s;\n", v0, v1, v0, v2)
		case 21:
			fmt.Fprintf(&body, "  if (!(%s instanceof Pt)) %s = new Pt(%s, %s);\n", v0, v1, v2, v3)
		case 22:
			fmt.Fprintf(&body, "  %s += %s.valueOf(); %s += leafAdd(%s, %s);\n", v0, v1, v2, v3, pickVar())
		case 23:
			fmt.Fprintf(&body, "  %s[%s] -= %s; %s[1] -= 2; --%s[0];\n", v0, v1, v2, v3, v0)
		case 24:
			fmt.Fprintf(&body, "  %s += %s[%s + %s]; %s += %s.length;\n", v0, v1, v2, v3, v2, v1)
		case 25:
			fmt.Fprintf(&body, "  %s[%s] = %s * %s; %s[%s] = %s & 7;\n", v0, v1, v2, v3, v0, v1, v2)
		case 26:
			fmt.Fprintf(&body, "  %s += arguments[%s]; %s += arguments.length; %s += arguments[1];\n", v0, v1, v2, v3)
		case 27:
			fmt.Fprintf(&body, "  %s += %s * 3; %s += %s & 7; %s += %s >> 1;\n", v0, v1, v2, v3, v0, v2)
		case 28:
			fmt.Fprintf(&body, "  %s += bounded(%s);\n", v0, v1)
		}
	}

	initA := pickInit(nextByte())
	initB := pickInit(nextByte())
	initI := int(nextByte() % 4)
	initS := int(nextByte()%5) - 1

	return fmt.Sprintf(`(function() {
  const proto = { x: 11, y: 22, next: { x: 33, y: 44 } };
  const qMap = new Map([[0, 10], [1, 20], [2, 30]]);
  function leafAdd(x, y) { return x + y; }
  function retX() { return this.x; }
  function Pt(x, y) { this.x = x; this.y = y; }
  function Pair(a, b) { this.a = a; this.b = b; }
  function Fwd() { this.init.apply(this, arguments); }
  Fwd.prototype.init = function(x, y) { this.x = x; this.y = y; };
  const bounded = (function() {
    const limit = 3;
    return function(x) {
      let sum = limit;
      for (let j = 0; j < limit; j++) {
        sum += x;
        if (false) { with ({}) {} }
      }
      return sum;
    };
  })();
  function target(a, b, i, s) {
    try {
%s      return ["ok", a, b, i, s];
    } catch (e) {
      return ["err", e && e.name ? e.name : String(e), a, b, i, s];
    }
  }
  const results = [];
  for (let iter = 0; iter < 4; iter++) {
    const a0 = %s;
    const b0 = %s;
    results.push([target(a0, b0, %d + (iter & 1), %d + iter), a0, b0]);
  }
  return results;
})()`, body.String(), initA, initB, initI, initS)
}

func TestOpIncUpvalLoopDstWrite(t *testing.T) {
	cxFast := newDiffContextTier(t, engine.ExecTierDefault)
	cxQuiet := newDiffContextTier(t, engine.ExecTierQuiet)
	cxRef := newSlowRefContext(t)
	cxUnopt := newSlowRefContext(t)
	assertFusionDiff(t, cxFast, cxQuiet, cxRef, cxUnopt, `(function() {
		let limit = 5;
		function runLt() {
			let i = 0;
			let n = -1;
			const seen = [];
			do {
				seen.push(n);
				if (i === 2) {
					break;
				}
			} while (++i < (n = limit));
			return [i, n, seen];
		}
		function runLe() {
			let i = 0;
			let n = -1;
			const seen = [];
			do {
				seen.push(n);
			} while (++i <= (n = limit));
			return [i, n, seen];
		}
		return [runLt(), runLe()];
	})()`)
}

func TestForwardCtorReturnThisStackPosition(t *testing.T) {
	const src = `
function F() {
	this.init.apply(this, arguments);
	return this;
}
F.prototype.init = function(shouldThrow) {
	if (shouldThrow) {
		throw new Error("boom");
	}
	this.stack = new Error("trace").stack;
};
function capture(fn) {
	try {
		return fn().stack;
	} catch (e) {
		return e.stack;
	}
}
function fFrame(stack) {
	for (const line of stack.split("\n")) {
		if (line.includes("new F ") || line.includes("at F ")) {
			return line.trim();
		}
	}
	return "";
}
// Warm the ForwardCtor cache, then compare cached new F() against Reflect.construct.
new F(false);
const cachedCapture = fFrame(capture(() => new F(false)));
const reflectCapture = fFrame(capture(() => Reflect.construct(F, [false])));
const cachedThrow = fFrame(capture(() => new F(true)));
const reflectThrow = fFrame(capture(() => Reflect.construct(F, [true])));
({
	F,
	cachedCapture,
	reflectCapture,
	cachedThrow,
	reflectThrow,
	captureEq: cachedCapture !== "" && cachedCapture === reflectCapture,
	throwEq: cachedThrow !== "" && cachedThrow === reflectThrow,
})
`
	for _, tc := range []struct {
		name     string
		trailing bool
		wantLen  int
	}{
		{
			name:    "6InstrReturnThis",
			wantLen: 6,
		},
		{
			name:     "7InstrTrailingReturnUndef",
			trailing: true,
			wantLen:  7,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eval := func(cx *engine.ExecutionContext) (heap.Value, error) {
				if !tc.trailing {
					return runScript(cx, "forward_ctor.js", src)
				}
				s, err := engine.ParseScriptWithTrailingReturnUndef(cx, "forward_ctor.js", wtf8.FromValidUTF8(nil, src), "F")
				if err != nil {
					return heap.Undefined, err
				}
				v, _, err := s.ScriptEvaluation()
				return v, err
			}

			cxFast := newDiffContextTier(t, engine.ExecTierDefault)
			cxQuiet := newDiffContextTier(t, engine.ExecTierQuiet)
			cxRef := newDiffContextTier(t, engine.ExecTierSlow)

			vFast, err := eval(cxFast)
			if err != nil {
				t.Fatalf("ExecTierDefault: %v", err)
			}
			vQuiet, err := eval(cxQuiet)
			if err != nil {
				t.Fatalf("ExecTierQuiet: %v", err)
			}
			vRef, err := eval(cxRef)
			if err != nil {
				t.Fatalf("ExecTierSlow: %v", err)
			}

			cxFast.Run(func() {
				o := vFast.Object()
				fp := heap.ObjectFn(cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String("F")))).Object()).Code()
				fp.Prepare()
				if got := len(fp.Code()); got != tc.wantLen {
					t.Errorf("len(F.Code()) = %d, want %d", got, tc.wantLen)
				}
				if fp.Code()[5].Op != bytecode.OpReturn {
					t.Errorf("F.Code()[5].Op = %v, want OpReturn", fp.Code()[5].Op)
				}
				if tc.trailing && fp.Code()[6].Op != bytecode.OpReturnUndef {
					t.Errorf("F.Code()[6].Op = %v, want OpReturnUndef", fp.Code()[6].Op)
				}
				if fp.ForwardCtor() == nil {
					t.Error("expected F to have ForwardCtor != nil")
				}
				for _, key := range []string{"captureEq", "throwEq"} {
					got := cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String(key))))
					if !heap.ToBoolean(got) {
						t.Errorf("%s = false, want true (cachedCapture=%q reflectCapture=%q cachedThrow=%q reflectThrow=%q)",
							key,
							cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String("cachedCapture")))).String(),
							cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String("reflectCapture")))).String(),
							cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String("cachedThrow")))).String(),
							cxFast.Get(o, heap.NamedKey(cxFast.Intern(wtf8.String("reflectThrow")))).String(),
						)
					}
				}
			})

			snapFast := snapshotOutcome(cxFast, vFast, nil)
			snapQuiet := snapshotOutcome(cxQuiet, vQuiet, nil)
			snapRef := snapshotOutcome(cxRef, vRef, nil)
			if snapFast != snapRef {
				t.Errorf("ExecTierDefault != ExecTierSlow:\ndefault: %s\nslow:    %s", snapFast, snapRef)
			}
			if snapQuiet != snapRef {
				t.Errorf("ExecTierQuiet != ExecTierSlow:\nquiet: %s\nslow:  %s", snapQuiet, snapRef)
			}
		})
	}
}

func FuzzFusionDifferential(f *testing.F) {
	// Seed corpus covering each fusion template and aliasing pattern.
	seeds := [][]byte{
		{0, 0, 1, 2, 3, 0, 1, 2, 0, 1, 0, 0},
		{1, 0, 1, 2, 3, 0, 1, 2, 0, 0, 1, 0},
		{2, 0, 1, 2, 3, 1, 2, 3, 0, 1, 2, 1},
		{3, 0, 1, 2, 3, 4, 0, 1, 2, 3, 1, 2},
		{5, 0, 1, 2, 3, 6, 0, 1, 2, 3, 3, 4},
		{7, 0, 1, 2, 3, 8, 0, 1, 2, 3, 5, 6},
		{9, 0, 0, 0, 0, 13, 0, 0, 0, 0, 5, 5},
		{10, 0, 1, 2, 3, 11, 0, 1, 2, 3, 5, 6},
		{12, 0, 1, 2, 3, 12, 1, 2, 3, 0, 0, 1},
	}
	for op := byte(14); op < fusionTemplates; op++ {
		f.Add([]byte{0, op, 0, 2, 1, 3, 14, 3, 1, 0, 2, 1, 8, 0, 3})
	}
	for _, s := range seeds {
		f.Add(s)
	}

	cxFast := newDiffContextTier(f, engine.ExecTierDefault)
	cxQuiet := newDiffContextTier(f, engine.ExecTierQuiet)
	cxRef := newSlowRefContext(f)
	cxUnopt := newSlowRefContext(f)

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64 {
			data = data[:64]
		}
		src := buildFuzzedFusionProgram(data)
		assertFusionDiff(t, cxFast, cxQuiet, cxRef, cxUnopt, src)
	})
}

const diffScriptAssertPrelude = `
function assert(cond, msg) {
	if (!cond) throw new Error(msg || "assertion failed");
}
assert.sameValue = function(actual, expected, msg) {
	if (!Object.is(actual, expected)) throw new Error(msg || ("got " + String(actual) + ", want " + String(expected)));
};
assert.notSameValue = function(actual, unexpected, msg) {
	if (Object.is(actual, unexpected)) throw new Error(msg || ("unexpected " + String(actual)));
};
assert.throws = function(expectedCtor, fn, msg) {
	let threw = false;
	try { fn(); } catch (e) {
		threw = true;
		if (!(e instanceof expectedCtor)) throw new Error(msg || ("wrong error: " + e));
	}
	if (!threw) throw new Error(msg || "expected throw");
};
assert.compareArray = function(actual, expected, msg) {
	if (actual.length !== expected.length) throw new Error(msg || "length mismatch");
	for (let i = 0; i < expected.length; i++) assert.sameValue(actual[i], expected[i], msg);
};
`

func TestFusionDifferentialScripts(t *testing.T) {
	dirs := []string{
		"arguments",
		"assignment",
		"array-methods",
		"bigint",
		"captured-variables",
		"concatenation-deque",
		"destructuring",
		"for-in",
		"general",
		"increment-index-reads",
	}
	for _, dir := range dirs {
		root := filepath.Join("..", "..", "..", "testdata", "scripts", dir)
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", root, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".js") {
				continue
			}
			path := filepath.Join(root, e.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", path, err)
			}
			src := string(data)
			// Skip module-only, async, or parse-negative fixtures.
			if strings.Contains(src, "flags: [module") || strings.Contains(src, "flags: [async") ||
				strings.Contains(src, "negative:") || strings.Contains(src, "$262") {
				continue
			}
			t.Run(dir+"/"+e.Name(), func(t *testing.T) {
				cxFast := newDiffContextTier(t, engine.ExecTierDefault)
				cxQuiet := newDiffContextTier(t, engine.ExecTierQuiet)
				cxRef := newSlowRefContext(t)
				cxUnopt := newSlowRefContext(t)
				for _, cx := range []*engine.ExecutionContext{cxFast, cxQuiet, cxRef, cxUnopt} {
					if _, err := runScript(cx, "assert.js", diffScriptAssertPrelude); err != nil {
						t.Fatalf("assert prelude failed: %v", err)
					}
				}
				assertFusionDiff(t, cxFast, cxQuiet, cxRef, cxUnopt, src)
			})
		}
	}
}

func TestScopeResolutionLoopHoistDifferential(t *testing.T) {
	scripts := []struct {
		name string
		src  string
	}{
		{
			name: "nested_scope_shadowing",
			src: `(function() {
				const x = 100;
				return (function() {
					let sum = 0;
					for (let i = 0; i < 4; i++) {
						sum += x;
						{ const x = i; sum += x; }
						switch (i) { case 1: let x = 10; sum += x; break; }
						try { throw i; } catch (x) { sum += x; }
					}
					return sum;
				})();
			})()`,
		},
		{
			name: "annex_b_block_func_not_hoisted_stale",
			src: `(function() {
				var f = 1;
				return (function() {
					let out = 0;
					for (let i = 0; i < 2; i++) {
						out += typeof f === "number" ? f : 10;
					}
					return out;
				})() + (function() {
					if (true) { function f() {} }
					return typeof f;
				})();
			})()`,
		},
		{
			name: "class_scope_shadowing_in_loop",
			src: `(function() {
				const C = 7;
				return (function() {
					let sum = 0;
					for (let i = 0; i < 3; i++) {
						sum += C;
						const k = class C { static v() { return typeof C; } };
						sum += k.v().length;
					}
					return sum;
				})();
			})()`,
		},
	}
	for _, tc := range scripts {
		t.Run(tc.name, func(t *testing.T) {
			cxFast := newDiffContextTier(t, engine.ExecTierDefault)
			cxQuiet := newDiffContextTier(t, engine.ExecTierQuiet)
			cxRef := newSlowRefContext(t)
			cxUnopt := newSlowRefContext(t)
			assertFusionDiff(t, cxFast, cxQuiet, cxRef, cxUnopt, tc.src)
		})
	}

	// Module top-level const hoisting and TDZ preservation.
	modules := []struct {
		name string
		src  string
	}{
		{
			name: "module_const_loop_and_closure",
			src: `
				const K = 13;
				let total = 0;
				for (let i = 0; i < 5; i++) {
					total += K + i;
				}
				const addK = (n) => {
					let s = 0;
					for (let i = 0; i < n; i++) s += K;
					return s;
				};
				globalThis.__modResult = total + addK(3);
			`,
		},
		{
			name: "module_hoisted_fn_tdz_zero_iters",
			src: `
				function run(n) {
					let s = 0;
					for (let i = 0; i < n; i++) s += K;
					return s;
				}
				const before = run(0);
				const K = 5;
				globalThis.__modResult = before * 100 + run(4);
			`,
		},
		{
			name: "module_hoisted_fn_tdz_throws",
			src: `
				function run() {
					let s = 0;
					for (let i = 0; i < K; i++) s += i;
					return s;
				}
				let caught = false;
				try { run(); } catch (e) { caught = e instanceof ReferenceError; }
				const K = 4;
				globalThis.__modResult = (caught ? 100 : 0) + run();
			`,
		},
	}
	for _, tc := range modules {
		t.Run(tc.name, func(t *testing.T) {
			runMod := func(tier uint8) string {
				cx := newDiffContextTier(t, tier)
				mod, err := cx.ParseModule(nil, "mod.mjs", tc.src, nil)
				if err != nil {
					return "ERR:" + err.Error()
				}
				if err := mod.Link(); err != nil {
					return "ERR:" + err.Error()
				}
				if _, err := mod.Evaluate(); err != nil {
					return snapshotOutcome(cx, heap.Undefined, err)
				}
				for {
					ran, err := cx.RunJobs()
					if err != nil {
						return snapshotOutcome(cx, heap.Undefined, err)
					}
					if !ran {
						break
					}
				}
				var res heap.Value
				cx.Run(func() {
					if d, ok := cx.GetOwnProperty(heap.RealmGlobal(engine.RealmPartOf(cx)), heap.NamedKey(cx.Intern("__modResult"))); ok {
						res = d.Value()
					}
				})
				return snapshotOutcome(cx, res, nil)
			}
			gotFast := runMod(engine.ExecTierDefault)
			gotQuiet := runMod(engine.ExecTierQuiet)
			gotSlow := runMod(engine.ExecTierSlow)
			if gotFast != gotQuiet || gotFast != gotSlow {
				t.Errorf("module %s diverged: default=%s quiet=%s slow=%s", tc.name, gotFast, gotQuiet, gotSlow)
			}
		})
	}
}

func TestRegExpQuietDifferential(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "match_global_and_legacy",
			src: `(function() {
				const r = /([a-z]+)(\d+)/g;
				const m = "a1 b22 c333".match(r);
				return [m, r.lastIndex, RegExp.$1, RegExp.$2, RegExp.lastMatch, RegExp.leftContext, RegExp.rightContext];
			})()`,
		},
		{
			name: "match_non_global_sticky",
			src: `(function() {
				const r = /ab/y;
				r.lastIndex = 2;
				const m1 = "xxab".match(r);
				const li1 = r.lastIndex;
				const m2 = "xxab".match(r);
				return [m1 ? m1[0] : null, li1, m2, r.lastIndex];
			})()`,
		},
		{
			name: "replace_all_substitutions",
			src: `(function() {
				const r1 = /(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)/g;
				const s1 = "0abcdefghij1".replace(r1, "$$|$&|$` + "`" + `|$'|$1|$9|$10|$11|$0|$x");
				const r2 = /(?<first>[a-z]+)-(?<second>\d+)/g;
				const s2 = "foo-12 bar-34".replace(r2, "$<second>:$<first>:$<missing>:$<unclosed");
				return [s1, s2, RegExp.$1, RegExp.$2, r1.lastIndex, r2.lastIndex];
			})()`,
		},
		{
			name: "replace_literal_and_empty_match",
			src: `(function() {
				const r = /a*/g;
				const s = "bab".replace(r, "[$&]");
				const r2 = /foo/g;
				const s2 = "foo bar foo".replace(r2, "baz");
				return [s, s2, r.lastIndex, r2.lastIndex, RegExp.lastMatch];
			})()`,
		},
		{
			name: "exec_test_search_split",
			src: `(function() {
				const r = /(\w+)=(\d+)/g;
				const e1 = r.exec("a=1 b=2");
				const li1 = r.lastIndex;
				const t1 = r.test("a=1 b=2");
				const li2 = r.lastIndex;
				const srch = "hello world".search(/wor/);
				const sp = "a1b22c333d".split(/(\d+)/, 5);
				return [e1 ? [e1[0], e1[1], e1[2], e1.index] : null, li1, t1, li2, srch, sp, RegExp.$1, RegExp.$2];
			})()`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := func(disableQuiet bool) string {
				cx := newDiffContextTier(t, engine.ExecTierDefault)
				engine.SetDisableQuietKernels(cx, disableQuiet)
				v, err := runScript(cx, "regexpdiff.js", tc.src)
				return snapshotOutcomeWithStack(cx, v, err)
			}
			gotQuiet := run(false)
			gotSlow := run(true)
			if gotQuiet != gotSlow {
				t.Errorf("%s diverged:\nquiet: %s\nslow:  %s", tc.name, gotQuiet, gotSlow)
			}
		})
	}
}
