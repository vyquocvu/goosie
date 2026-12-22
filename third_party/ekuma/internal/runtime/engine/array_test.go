// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// TestArrayWithLengthFilledFromEnd tests that filling an array created with its length from the
// end keeps every element in the storage of the elements, which needs no key for an index.
func TestArrayWithLengthFilledFromEnd(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "warm", `Array`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	before := engine.InternedCount(cx)
	if _, err := runScript(cx, "fill", `o = new Array(500); for (i = 499; i >= 0; i--) o[i] = i;`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got := engine.InternedCount(cx); got != before {
		t.Errorf("got %d interned strings, want %d", got, before)
	}
}

func TestPushCapacityAfterLongRuns(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "build", `
		function build(n, a = []) {
			while (a.length < n) a.push(a.length);
			return a;
		}
		build(256);
		build(256);
		// Leave a 64-element shifted prefix in the old backing heap.
		const shifted = new Array(128).fill(0);
		for (let i = 0; i < 64; i++) shifted.shift();
		shifted.length = 0;
		build(8, shifted);
	`)
	if err != nil {
		t.Fatal(err)
	}
	// Filling the first grown buffer can reserve space based on past runs.
	if got := engine.ElementStorage(v); got <= 8 || got > 64 {
		t.Errorf("capacity after long runs: got %d, want more than 8 and at most 64", got)
	}
	v, err = runScript(cx, "short", "build(8)")
	if err != nil {
		t.Fatal(err)
	}
	if got := engine.ElementStorage(v); got > 8 {
		t.Errorf("capacity after a short run: got %d, want at most 8", got)
	}
}

// TestPushCapacityOfInPlacePushes tests that the pushes that the interpreter runs in place leave the
// hints for the capacity of later arrays that the generic calls leave.
func TestPushCapacityOfInPlacePushes(t *testing.T) {
	var capacities []int
	for _, push := range []string{"a.push(a.length)", "Reflect.apply(Array.prototype.push, a, [a.length])"} {
		cx := newTestContext(t)
		v, err := runScript(cx, "build", `
			function build(n) {
				var a = [];
				while (a.length < n) `+push+`;
				return a;
			}
			build(40);
			build(40);
			build(8);
		`)
		if err != nil {
			t.Fatal(err)
		}
		capacities = append(capacities, engine.ElementStorage(v))
	}
	if capacities[0] != capacities[1] {
		t.Errorf("capacity after the pushes in place: got %d, want %d after the generic calls", capacities[0], capacities[1])
	}
}

func TestIndexedPrototypePromotion(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "boxed",
			src:  `({0: "boxed"});`,
		},
		{
			name: "packed",
			src:  `const a = []; for (let i = 0; i < 24; i++) a.push(i); a;`,
		},
		{
			name: "sparse",
			src:  `Object.defineProperty({}, 500, {value: 1});`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			v, err := runScript(cx, "prototype", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			o := v.Object()
			if tc.name == "packed" && heap.ObjectRaw(o).NumCount() == 0 {
				t.Fatal("prototype fixture has no packed elements")
			}
			space := heap.ObjectShape(o).Space()
			if heap.SpaceProtoElemsDirty(space) {
				t.Fatal("indexed object dirtied the prototype summary before promotion")
			}
			cx.NewObject(o)
			if !heap.SpaceProtoElemsDirty(space) {
				t.Error("promoting an indexed object left the prototype summary clear")
			}
		})
	}
}

func TestNumericArrayOperationsKeepPackedStorage(t *testing.T) {
	const setup = `
		function numbers() {
			const a = [];
			for (let i = 0; i < 41; i++) a[i] = i;
			return a;
		}
	`
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "spread after a numeric prefix",
			src:  `[-1, ...numbers(), ...[41, 42]]`,
			want: `a.length === 44 && a[0] === -1 && a[41] === 40 && a[43] === 42`,
		},
		{
			name: "spread into call arguments",
			src: `(() => {
				const a = numbers();
				function f(x) { a[0] = 100; return x + arguments[40]; }
				if (f(...a) !== 40) throw Error();
				return a;
			})()`,
			want: `a.length === 41 && a[0] === 100`,
		},
		{
			name: "multiple arguments to push across growth",
			src: `(() => {
				const a = [];
				for (let i = 0; i < 40; i += 2) a.push(i, i + 1);
				return a;
			})()`,
			want: `a.length === 40 && a[15] === 15 && a[16] === 16 && a[39] === 39`,
		},
		{
			name: "splice moves elements in both directions",
			src: `(() => {
				const a = numbers();
				const removed = a.splice(38, 1, -1, -2);
				if (removed.length !== 1 || removed[0] !== 38 || a.pop() !== 40) throw Error();
				removed[0] = 0;
				a.splice(38, 2);
				return a;
			})()`,
			want: `a.length === 39 && a[37] === 37 && a[38] === 39`,
		},
		{
			name: "splice returns a packed copy after a mixed insertion",
			src: `(() => {
				const a = numbers();
				const removed = a.splice(1, 20, "mixed");
				if (a.length !== 22 || a[1] !== "mixed" || a[2] !== 21) throw Error();
				return removed;
			})()`,
			want: `a.length === 20 && a[0] === 1 && a[19] === 20`,
		},
		{
			name: "destructuring rest copies a packed suffix",
			src: `(() => {
				const a = numbers();
				const [, ...rest] = a;
				rest[0] = -1;
				a[2] = -2;
				if (a[1] !== 1 || rest[1] !== 2) throw Error();
				return rest;
			})()`,
			want: `a.length === 40 && a[0] === -1 && a[39] === 40`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			v, err := runScript(cx, tc.name, setup+`var a = `+tc.src+`; if (!(`+tc.want+`)) throw Error(); a;`)
			if err != nil {
				t.Fatal(err)
			}
			if n := heap.ObjectRaw(heap.ValueRawObject(v)).NumCount(); n != heap.ElementCount(v) || n == 0 {
				t.Errorf("got %d packed numbers in an array of %d elements", n, heap.ElementCount(v))
			}
		})
	}
}

// TestUnpackedSliceReleasesNumbers tests that a slice of a packed array keeps its old numbers
// unreachable once a store of another value boxes its elements.
func TestUnpackedSliceReleasesNumbers(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "slice", `
		var a = [];
		for (var i = 0; i < 100; i++) a.push(i);
		var b = a.slice();
		b;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if heap.ObjectRaw(heap.ValueRawObject(v)).NumCount() == 0 {
		t.Fatal("the slice of a packed array is not packed")
	}
	w := weak.Make(&heap.ObjectRaw(heap.ValueRawObject(v)).Nums()[0])
	if _, err := runScript(cx, "unpack", `b[0] = "x";`); err != nil {
		t.Fatal(err)
	}
	if heap.ObjectRaw(heap.ValueRawObject(v)).NumCount() != 0 {
		t.Fatal("the slice is still packed after a store of a string")
	}
	runtime.GC()
	if w.Value() != nil {
		t.Error("the unpacked slice keeps its old numbers reachable")
	}
	runtime.KeepAlive(v)
}

func TestPackedIntsToPackedNumsGrowthAndInterrupt(t *testing.T) {
	cx := newTestContext(t)
	// Build a PackedInts src (len > 128) and a PackedNums dst (has 1.5), then repeatedly
	// append src into dst via AppendElementsOf.
	v, err := runScript(cx, "setup", `
		const src = [];
		for (let i = 0; i < 200; i++) src.push(i);
		const dst = [1.5];
		for (let i = 0; i < 32; i++) dst.push(i + 0.5);
		({src, dst});
	`)
	if err != nil {
		t.Fatal(err)
	}
	src := cx.Get(v.Object(), heap.NamedKey(cx.Intern("src"))).Object()
	dst := cx.Get(v.Object(), heap.NamedKey(cx.Intern("dst"))).Object()
	if !heap.ObjectRaw(src).IsPackedInts() || len(heap.ObjectRaw(src).Ints()) != 200 {
		t.Fatalf("src packed ints = (%t, %d), want (true, 200)", heap.ObjectRaw(src).IsPackedInts(), len(heap.ObjectRaw(src).Ints()))
	}
	if heap.ObjectRaw(dst).NumCount() == 0 {
		t.Fatal("expected PackedNums dst array")
	}

	var capChanges int
	prevCap := heap.ObjectElemRoom(dst)
	for range 100 {
		if !heap.RealmAppendElementsOf(engine.RealmPartOf(cx), dst, int64(heap.ObjectLength(dst)), src) {
			t.Fatal("AppendElementsOf returned false")
		}
		if c := heap.ObjectElemRoom(dst); c != prevCap {
			capChanges++
			prevCap = c
		}
	}
	// Geometric growth requires O(log n) reallocations instead of 100 exact-capacity reallocations.
	if capChanges > 30 {
		t.Errorf("AppendElementsOf capChanges = %d, want <= 30 (geometric growth)", capChanges)
	}
	wantLen := 33 + 100*200
	if int(heap.ObjectLength(dst)) != wantLen {
		t.Fatalf("length = %d, want %d", heap.ObjectLength(dst), wantLen)
	}
	if nums := heap.ObjectRaw(dst).Nums(); nums[0] != 1.5 || nums[33] != 0 || nums[wantLen-1] != 199 {
		t.Fatalf("dst values mismatch: [0]=%v [33]=%v [last]=%v", nums[0], nums[33], nums[wantLen-1])
	}

	// Verify polling during large PackedInts -> PackedNums widening.
	largeV, err := runScript(cx, "large", `
		const big = [];
		for (let i = 0; i < 70000; i++) big.push(i);
		const numDst = [1.5];
		for (let i = 0; i < 32; i++) numDst.push(i + 0.5);
		({big, numDst});
	`)
	if err != nil {
		t.Fatal(err)
	}
	bigSrc := cx.Get(largeV.Object(), heap.NamedKey(cx.Intern("big"))).Object()
	numDst := cx.Get(largeV.Object(), heap.NamedKey(cx.Intern("numDst"))).Object()
	wantErr := errors.New("widen interrupt")
	cx.Interrupt(wantErr)
	var caught error
	func() {
		defer func() {
			if r := recover(); r != nil {
				if sig, ok := r.(*heap.InterruptSignal); ok {
					caught = sig.Cause
				} else {
					panic(r)
				}
			}
		}()
		heap.RealmAppendElementsOf(engine.RealmPartOf(cx), numDst, int64(heap.ObjectLength(numDst)), bigSrc)
	}()
	cx.ClearInterrupt()
	if !errors.Is(caught, wantErr) {
		t.Errorf("widening interruption: got %v, want %v", caught, wantErr)
	}
}

func BenchmarkAppendPackedIntsToPackedNums(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	v, err := runScript(cx, "setup", `
		const src = [];
		for (let i = 0; i < 200; i++) src.push(i);
		const tpl = [1.5];
		for (let i = 0; i < 32; i++) tpl.push(i + 0.5);
		({src, tpl});
	`)
	if err != nil {
		b.Fatal(err)
	}
	src := cx.Get(v.Object(), heap.NamedKey(cx.Intern("src"))).Object()
	tpl := cx.Get(v.Object(), heap.NamedKey(cx.Intern("tpl"))).Object()
	if !heap.ObjectRaw(src).IsPackedInts() {
		b.Fatal("src is not PackedInts")
	}
	if !heap.ObjectRaw(tpl).IsPackedNums() {
		b.Fatal("tpl is not PackedNums")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		dst, ok := heap.RealmCopyElementRange(engine.RealmPartOf(cx), tpl, 0, int64(heap.ObjectLength(tpl)))
		if !ok || !heap.ObjectRaw(dst).IsPackedNums() {
			b.Fatal("dst is not PackedNums")
		}
		for range 50 {
			if !heap.RealmAppendElementsOf(engine.RealmPartOf(cx), dst, int64(heap.ObjectLength(dst)), src) {
				b.Fatal("AppendElementsOf failed")
			}
		}
	}
}

func BenchmarkArrayCopyWithinDense(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
	}{
		{
			name:  "PackedInts",
			setup: `const a = []; for (let i = 0; i < 10000; i++) a.push(i);`,
		},
		{
			name:  "PackedNums",
			setup: `const a = [1.5]; for (let i = 1; i < 10000; i++) a.push(i + 0.5);`,
		},
		{
			name:  "Boxed",
			setup: `const a = []; for (let i = 0; i < 10000; i++) a.push("x");`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			if _, err := runScript(cx, "setup", tc.setup+`
				function run(n) {
					for (let i = 0; i < n; i++) {
						a.copyWithin(100, 0, 5000);
					}
					return a[100];
				}
			`); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(cx, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func TestArraySliceAndSpliceStorage(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "setup", `
		const intTemplate = [];
		for (let i = 0; i < 200; i++) intTemplate.push(i);
		function makeInts() {
			return intTemplate.slice();
		}
		const numTemplate = [];
		for (let i = 0; i < 200; i++) numTemplate.push(i === 2 ? -0 : i === 3 ? NaN : i + 0.5);
		function makeNums() {
			return numTemplate.slice();
		}
		const objs = [];
		for (let i = 0; i < 200; i++) objs.push({ i });
		function makeBoxed(n) {
			const a = [];
			for (let i = 0; i < n; i++) a.push(i % 2 === 0 ? "s" + i : objs[i]);
			return a;
		}
		function makeHoley(n) {
			const a = new Array(n);
			for (let i = 0; i < n; i++) {
				if (i % 5 !== 0) a[i] = i;
			}
			return a;
		}
		function eq(a, b) {
			if (a.length !== b.length) return false;
			for (let i = 0; i < a.length; i++) {
				if ((i in a) !== (i in b) || !Object.is(a[i], b[i])) return false;
			}
			return true;
		}
		const lengths = [0, 1, 16, 17, 100];
		const out = { slice: {}, splice: {}, checks: [] };

		for (const kind of ["ints", "nums", "boxed", "holey"]) {
			const make = kind === "ints" ? makeInts : kind === "nums" ? makeNums : kind === "boxed" ? makeBoxed : makeHoley;
			out.slice[kind] = {};
			out.splice[kind] = {};
			const src = make(200);
			for (const len of lengths) {
				const start = 1;
				const end = start + len;
				const sl = src.slice(start, end);
				const expected = new Array(len);
				for (let i = 0; i < len; i++) {
					if ((start + i) in src) expected[i] = src[start + i];
				}
				if (!eq(sl, expected)) out.checks.push("slice " + kind + " len=" + len);
				out.slice[kind]["n" + len] = sl;
				// Ensure returned slice does not alias source heap.
				if (len > 0) {
					const sl2 = src.slice(start, end);
					const orig = src[start];
					sl2[0] = "mutated";
					if (!Object.is(src[start], orig)) out.checks.push("slice alias " + kind + " len=" + len);
				}

				const spSrc = make(200);
				const rem = spSrc.splice(start, len);
				if (!eq(rem, expected)) out.checks.push("splice rem " + kind + " len=" + len);
				const wantAfter = new Array(200 - len);
				for (let i = 0; i < start; i++) {
					if (i in src) wantAfter[i] = src[i];
				}
				for (let i = end; i < 200; i++) {
					if (i in src) wantAfter[i - len] = src[i];
				}
				if (!eq(spSrc, wantAfter)) out.checks.push("splice after " + kind + " len=" + len);
				out.splice[kind]["n" + len] = rem;
				if (len > 0) {
					const spSrc2 = make(200);
					const rem2 = spSrc2.splice(start, len);
					const origAfter = spSrc2[0];
					rem2[0] = "mutated";
					if (!Object.is(spSrc2[0], origAfter)) out.checks.push("splice alias " + kind + " len=" + len);
				}
			}
		}

		// start > end returns empty array; custom @@species still runs even for empty slice.
		const ints = makeInts(200);
		const emptyRev = ints.slice(10, 5);
		if (emptyRev.length !== 0) out.checks.push("slice start>end");
		class SubArray extends Array {}
		const sub = new SubArray(1, 2, 3);
		if (!(sub.slice(2, 1) instanceof SubArray)) out.checks.push("slice species empty");

		out.srcInts = makeInts(200);
		out.srcNums = makeNums(200);
		out.srcBoxed = makeBoxed(200);
		out;
	`)
	if err != nil {
		t.Fatal(err)
	}
	out := v.Object()
	checks := cx.Get(out, heap.NamedKey(cx.Intern("checks"))).Object()
	if heap.ObjectLength(checks) != 0 {
		var msgs []string
		for i := uint32(0); i < heap.ObjectLength(checks); i++ {
			el, _ := heap.ObjectElementAt(checks, i)
			msgs = append(msgs, string(el.String()))
		}
		t.Fatalf("slice/splice checks failed: %v", msgs)
	}

	if !heap.ObjectRaw(cx.Get(out, heap.NamedKey(cx.Intern("srcInts"))).Object()).IsPackedInts() {
		t.Fatal("srcInts is not PackedInts")
	}
	if !heap.ObjectRaw(cx.Get(out, heap.NamedKey(cx.Intern("srcNums"))).Object()).IsPackedNums() {
		t.Fatal("srcNums is not PackedNums")
	}
	if heap.ObjectRaw(cx.Get(out, heap.NamedKey(cx.Intern("srcBoxed"))).Object()).IsPacked() {
		t.Fatal("srcBoxed should not be packed")
	}

	for _, op := range []string{"slice", "splice"} {
		opObj := cx.Get(out, heap.NamedKey(cx.Intern(wtf8.String(op)))).Object()
		for _, kind := range []string{"ints", "nums", "boxed", "holey"} {
			kindObj := cx.Get(opObj, heap.NamedKey(cx.Intern(wtf8.String(kind)))).Object()
			for _, n := range []int{0, 1, 16, 17, 100} {
				arr := cx.Get(kindObj, heap.NamedKey(cx.Intern(wtf8.String(fmt.Sprintf("n%d", n))))).Object()
				raw := heap.ObjectRaw(arr)
				switch {
				case n <= heap.MaxInlineObjectValues:
					if raw.IsPacked() {
						t.Errorf("%s %s len=%d: got packed, want boxed inline", op, kind, n)
					}
				case kind == "ints":
					if !raw.IsPackedInts() {
						t.Errorf("%s %s len=%d: want PackedInts", op, kind, n)
					}
				case kind == "nums":
					if !raw.IsPackedNums() {
						t.Errorf("%s %s len=%d: want PackedNums", op, kind, n)
					}
				default:
					if raw.IsPacked() {
						t.Errorf("%s %s len=%d: want boxed", op, kind, n)
					}
				}
			}
		}
	}
}

func TestArraySplicePackedIntsTransitions(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "splice_ints", `
		const intTemplate = [];
		for (let i = 0; i < 200; i++) intTemplate.push(i);
		function makeInts() {
			return intTemplate.slice();
		}
		const checks = [];

		// 1. Pure deletion keeps PackedInts (including shrinking past oversized threshold).
		const delArr = makeInts();
		const del1 = delArr.splice(10, 1);
		if (del1.length !== 1 || del1[0] !== 10 || delArr.length !== 199 || delArr[10] !== 11) {
			checks.push("pure del 1");
		}
		const del16 = delArr.splice(10, 16);
		if (del16.length !== 16 || del16[0] !== 11 || del16[15] !== 26 || delArr[10] !== 27) {
			checks.push("pure del 16");
		}
		const del20 = delArr.splice(10, 20);
		if (del20.length !== 20 || del20[0] !== 27 || del20[19] !== 46 || delArr[10] !== 47) {
			checks.push("pure del 20");
		}
		const shrinkArr = makeInts();
		shrinkArr.splice(0, 180);
		if (shrinkArr.length !== 20 || shrinkArr[0] !== 180 || shrinkArr[19] !== 199) {
			checks.push("shrink");
		}

		// 2. int32 insertion and growth keep PackedInts.
		const insInt = makeInts();
		const insRem = insInt.splice(10, 1, 99);
		if (insRem.length !== 1 || insRem[0] !== 10 || insInt.length !== 200 || insInt[10] !== 99 || insInt[11] !== 11) {
			checks.push("ins int32 replace");
		}
		insInt.splice(10, 0, -2147483648, 0, 2147483647);
		if (insInt.length !== 203 || insInt[10] !== -2147483648 || !Object.is(insInt[11], 0) || insInt[12] !== 2147483647 || insInt[13] !== 99) {
			checks.push("ins int32 bounds");
		}
		const growInt = makeInts();
		const extra = makeInts();
		growInt.splice(50, 2, ...extra);
		if (growInt.length !== 398 || growInt[49] !== 49 || growInt[50] !== 0 || growInt[249] !== 199 || growInt[250] !== 52) {
			checks.push("grow int32");
		}

		// 3. -0 insertion widens PackedInts -> PackedNums and preserves -0.
		const negZero = makeInts();
		negZero.splice(10, 0, -0);
		if (negZero.length !== 201 || !Object.is(negZero[10], -0) || 1 / negZero[10] !== -Infinity || negZero[9] !== 9 || negZero[11] !== 10) {
			checks.push("negZero");
		}

		// 4. float64 and int32-overflow insertion widen PackedInts -> PackedNums.
		const floatIns = makeInts();
		floatIns.splice(10, 0, 1.5);
		if (floatIns.length !== 201 || floatIns[10] !== 1.5 || floatIns[11] !== 10) {
			checks.push("floatIns");
		}
		const overInt = makeInts();
		overInt.splice(10, 1, 2147483648);
		if (overInt.length !== 200 || overInt[10] !== 2147483648 || overInt[11] !== 11) {
			checks.push("overInt");
		}

		// 5. String insertion unpacks PackedInts directly to boxed.
		const strIns = makeInts();
		const strRem = strIns.splice(10, 1, "x", "y", "z");
		if (strRem.length !== 1 || strRem[0] !== 10 || strIns.length !== 202 || strIns[10] !== "x" || strIns[12] !== "z" || strIns[13] !== 11) {
			checks.push("strIns");
		}

		({
			checks,
			delArr, del1, del16, del20, shrinkArr,
			insInt, growInt,
			negZero, floatIns, overInt,
			strIns, strRem,
			holeTarget: makeInts(),
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	res := v.Object()
	checks := cx.Get(res, heap.NamedKey(cx.Intern("checks"))).Object()
	if heap.ObjectLength(checks) != 0 {
		var msgs []string
		for i := uint32(0); i < heap.ObjectLength(checks); i++ {
			el, _ := heap.ObjectElementAt(checks, i)
			msgs = append(msgs, string(el.String()))
		}
		t.Fatalf("splice transition checks failed: %v", msgs)
	}

	get := func(name string) *heap.Object {
		return cx.Get(res, heap.NamedKey(cx.Intern(wtf8.String(name)))).Object()
	}

	for _, name := range []string{"delArr", "del20", "shrinkArr", "insInt", "growInt"} {
		if !heap.ObjectRaw(get(name)).IsPackedInts() {
			t.Errorf("%s: expected PackedInts", name)
		}
	}
	for _, name := range []string{"del1", "del16", "strRem"} {
		if heap.ObjectRaw(get(name)).IsPacked() {
			t.Errorf("%s: expected boxed inline array", name)
		}
	}
	for _, name := range []string{"negZero", "floatIns", "overInt"} {
		if !heap.ObjectRaw(get(name)).IsPackedNums() {
			t.Errorf("%s: expected PackedNums", name)
		}
	}
	if heap.ObjectRaw(get("strIns")).IsPacked() {
		t.Error("strIns: expected boxed array")
	}

	// 6. Hole insertion via SpliceElements unpacks PackedInts to boxed and preserves the hole.
	holeTarget := get("holeTarget")
	if !heap.ObjectRaw(holeTarget).IsPackedInts() {
		t.Fatal("holeTarget is not PackedInts")
	}
	rem, ok := heap.RealmSpliceElements(engine.RealmPartOf(cx), holeTarget, int64(heap.ObjectLength(holeTarget)), 10, 0, []heap.Value{heap.Hole})
	if !ok {
		t.Fatal("SpliceElements with Hole failed")
	}
	if heap.ObjectLength(rem) != 0 || heap.ObjectLength(holeTarget) != 201 {
		t.Fatalf("unexpected lengths: rem=%d target=%d", heap.ObjectLength(rem), heap.ObjectLength(holeTarget))
	}
	if heap.ObjectRaw(holeTarget).IsPacked() {
		t.Error("holeTarget should be unpacked after Hole insertion")
	}
	if heap.ObjectHasElementAt(holeTarget, 10) {
		t.Error("holeTarget[10] should be a hole")
	}
	if el, ok := heap.ObjectElementAt(holeTarget, 11); !ok || el.Number() != 10 {
		t.Errorf("holeTarget[11] = (%v, %t), want (10, true)", el, ok)
	}
}

func TestArraySliceAndSpliceAllocs(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "alloc_setup", `
		const ints = [];
		for (let i = 0; i < 200; i++) ints.push(i);
		const nums = [0.5];
		for (let i = 1; i < 200; i++) nums.push(i + 0.5);
		const boxed = [];
		for (let i = 0; i < 200; i++) boxed.push("s" + i);
		({ ints, nums, boxed });
	`)
	if err != nil {
		t.Fatal(err)
	}
	setup := v.Object()
	ints := cx.Get(setup, heap.NamedKey(cx.Intern("ints"))).Object()
	nums := cx.Get(setup, heap.NamedKey(cx.Intern("nums"))).Object()
	boxed := cx.Get(setup, heap.NamedKey(cx.Intern("boxed"))).Object()
	if !heap.ObjectRaw(ints).IsPackedInts() || !heap.ObjectRaw(nums).IsPackedNums() || heap.ObjectRaw(boxed).IsPacked() {
		t.Fatalf("unexpected initial storage: ints=%t nums=%t boxedPacked=%t",
			heap.ObjectRaw(ints).IsPackedInts(), heap.ObjectRaw(nums).IsPackedNums(), heap.ObjectRaw(boxed).IsPacked())
	}

	// CopyElementRange: 1 alloc for lengths 0, 1, MaxInlineObjectValues across all representations.
	for _, tc := range []struct {
		name string
		arr  *heap.Object
	}{
		{"PackedInts", ints},
		{"PackedNums", nums},
		{"Boxed", boxed},
	} {
		for _, n := range []int64{0, 1, heap.MaxInlineObjectValues} {
			var sink *heap.Object
			allocs := testing.AllocsPerRun(50, func() {
				var ok bool
				sink, ok = heap.RealmCopyElementRange(engine.RealmPartOf(cx), tc.arr, 10, 10+n)
				if !ok {
					t.Fatal("CopyElementRange returned false")
				}
			})
			if heap.ObjectLength(sink) != uint32(n) {
				t.Fatalf("%s CopyElementRange len=%d: got %d", tc.name, n, heap.ObjectLength(sink))
			}
			if allocs != 1 {
				t.Errorf("%s CopyElementRange len=%d: got %.1f allocs/op, want 1", tc.name, n, allocs)
			}
		}
	}

	// SpliceElements: 1 alloc for small removed arrays (0, 1, MaxInlineObjectValues),
	// and PackedInts stays un-widened on pure deletion and int32 replacement.
	const runs = 20
	for _, tc := range []struct {
		name       string
		makeScript string
		checkKeep  func(*heap.Object) bool
		item       heap.Value
	}{
		{
			name:       "PackedInts",
			makeScript: `(() => { const a = []; for (let i = 0; i < 200; i++) a.push(i); return a; })()`,
			checkKeep:  func(o *heap.Object) bool { return heap.ObjectRaw(o).IsPackedInts() },
			item:       heap.Number(99),
		},
		{
			name:       "PackedNums",
			makeScript: `(() => { const a = [0.5]; for (let i = 1; i < 200; i++) a.push(i + 0.5); return a; })()`,
			checkKeep:  func(o *heap.Object) bool { return heap.ObjectRaw(o).IsPackedNums() },
			item:       heap.Number(math.Copysign(0, -1)),
		},
		{
			name:       "Boxed",
			makeScript: `(() => { const a = []; for (let i = 0; i < 200; i++) a.push("s" + i); return a; })()`,
			checkKeep:  func(o *heap.Object) bool { return !heap.ObjectRaw(o).IsPacked() },
			item:       heap.Undefined,
		},
	} {
		for _, del := range []int64{0, 1, heap.MaxInlineObjectValues} {
			// Pre-build runs+1 fresh arrays so AllocsPerRun measures only SpliceElements itself.
			pool := make([]*heap.Object, runs+1)
			for i := range pool {
				av, err := runScript(cx, "pool", tc.makeScript)
				if err != nil {
					t.Fatal(err)
				}
				pool[i] = av.Object()
			}
			idx := 0
			var sink *heap.Object
			allocs := testing.AllocsPerRun(runs, func() {
				o := pool[idx]
				idx++
				var ok bool
				sink, ok = heap.RealmSpliceElements(engine.RealmPartOf(cx), o, int64(heap.ObjectLength(o)), 10, del, nil)
				if !ok {
					t.Fatal("SpliceElements returned false")
				}
			})
			if heap.ObjectLength(sink) != uint32(del) {
				t.Fatalf("%s SpliceElements del=%d: got removed len %d", tc.name, del, heap.ObjectLength(sink))
			}
			if allocs != 1 {
				t.Errorf("%s SpliceElements del=%d: got %.1f allocs/op, want 1", tc.name, del, allocs)
			}
			if !tc.checkKeep(pool[runs]) {
				t.Errorf("%s SpliceElements del=%d: storage representation unexpectedly changed", tc.name, del)
			}
		}

		// In-place 1-for-1 replacement keeps length constant and allocates only the removed array.
		av, err := runScript(cx, "repl", tc.makeScript)
		if err != nil {
			t.Fatal(err)
		}
		target := av.Object()
		items := []heap.Value{tc.item}
		var sink *heap.Object
		allocs := testing.AllocsPerRun(50, func() {
			var ok bool
			sink, ok = heap.RealmSpliceElements(engine.RealmPartOf(cx), target, int64(heap.ObjectLength(target)), 10, 1, items)
			if !ok {
				t.Fatal("SpliceElements replace returned false")
			}
		})
		if heap.ObjectLength(sink) != 1 {
			t.Fatalf("%s SpliceElements replace: got removed len %d", tc.name, heap.ObjectLength(sink))
		}
		if allocs != 1 {
			t.Errorf("%s SpliceElements replace: got %.1f allocs/op, want 1", tc.name, allocs)
		}
		if !tc.checkKeep(target) {
			t.Errorf("%s SpliceElements replace: storage representation unexpectedly changed", tc.name)
		}
	}
}

func TestAppendNumericValuesPreservesPackedInts(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "packed-ints-append", `
		const kept = [];
		for (let i = 0; i < 200; i++) kept.push(i);
		const widenedFloat = [];
		for (let i = 0; i < 200; i++) widenedFloat.push(i);
		const widenedNegZero = [];
		for (let i = 0; i < 200; i++) widenedNegZero.push(i);
		const unpacked = [];
		for (let i = 0; i < 200; i++) unpacked.push(i);

		({ kept, widenedFloat, widenedNegZero, unpacked });
	`)
	if err != nil {
		t.Fatal(err)
	}
	get := func(name wtf8.String) heap.Value {
		return cx.Get(v.Object(), heap.NamedKey(cx.Intern(name)))
	}
	kept := get("kept").Object()
	widenedFloat := get("widenedFloat").Object()
	widenedNegZero := get("widenedNegZero").Object()
	unpacked := get("unpacked").Object()
	for name, o := range map[string]*heap.Object{
		"kept":           kept,
		"widenedFloat":   widenedFloat,
		"widenedNegZero": widenedNegZero,
		"unpacked":       unpacked,
	} {
		if !heap.ObjectRaw(o).IsPackedInts() {
			t.Fatalf("%s: precondition failed, expected PackedInts", name)
		}
	}

	// Multi-arg push invokes AppendElements -> appendNumericValues.
	intVals := []heap.Value{
		heap.Number(200),
		heap.Number(201),
		heap.Number(202),
		heap.Number(-5),
		heap.Number(math.MaxInt32),
		heap.Number(math.MinInt32),
	}
	if n, ok := heap.RealmAppendElements(engine.RealmPartOf(cx), kept, intVals); !ok || n != 206 {
		t.Fatalf("AppendElements(kept, intVals) = (%d, %t), want (206, true)", n, ok)
	}
	for i := range 40 {
		batch := []heap.Value{
			heap.Number(float64(i)),
			heap.Number(float64(i + 1)),
			heap.Number(float64(i + 2)),
			heap.Number(float64(i + 3)),
			heap.Number(float64(i + 4)),
		}
		if _, ok := heap.RealmAppendElements(engine.RealmPartOf(cx), kept, batch); !ok {
			t.Fatalf("AppendElements(kept, batch %d) returned false", i)
		}
	}
	if !heap.ObjectRaw(kept).IsPackedInts() {
		t.Errorf("kept: expected PackedInts after int32 appends, got PackedNums=%t", heap.ObjectRaw(kept).IsPackedNums())
	}
	if heap.ObjectLength(kept) != 200+6+40*5 {
		t.Errorf("kept.length = %d, want %d", heap.ObjectLength(kept), 200+6+40*5)
	}
	if got := heap.ObjectRaw(kept).Int(int(heap.ObjectLength(kept)) - 1); got != 43 {
		t.Errorf("kept[last] = %d, want 43", got)
	}

	if n, ok := heap.RealmAppendElements(engine.RealmPartOf(cx), widenedFloat, []heap.Value{heap.Number(1), heap.Number(2.5), heap.Number(3)}); !ok || n != 203 {
		t.Fatalf("AppendElements(widenedFloat) = (%d, %t), want (203, true)", n, ok)
	}
	if !heap.ObjectRaw(widenedFloat).IsPackedNums() || heap.ObjectRaw(widenedFloat).IsPackedInts() {
		t.Errorf("widenedFloat: expected PackedNums, got PackedNums=%t PackedInts=%t",
			heap.ObjectRaw(widenedFloat).IsPackedNums(), heap.ObjectRaw(widenedFloat).IsPackedInts())
	}
	if got := heap.ObjectRaw(widenedFloat).Nums()[201]; got != 2.5 {
		t.Errorf("widenedFloat[201] = %v, want 2.5", got)
	}

	negZero := math.Copysign(0, -1)
	if n, ok := heap.RealmAppendElements(engine.RealmPartOf(cx), widenedNegZero, []heap.Value{heap.Number(1), heap.Number(negZero), heap.Number(3)}); !ok || n != 203 {
		t.Fatalf("AppendElements(widenedNegZero) = (%d, %t), want (203, true)", n, ok)
	}
	if !heap.ObjectRaw(widenedNegZero).IsPackedNums() || heap.ObjectRaw(widenedNegZero).IsPackedInts() {
		t.Errorf("widenedNegZero: expected PackedNums, got PackedNums=%t PackedInts=%t",
			heap.ObjectRaw(widenedNegZero).IsPackedNums(), heap.ObjectRaw(widenedNegZero).IsPackedInts())
	}
	if got := heap.ObjectRaw(widenedNegZero).Nums()[201]; got != 0 || !math.Signbit(got) {
		t.Errorf("widenedNegZero[201] = %v (signbit=%t), want -0", got, math.Signbit(got))
	}

	if n, ok := heap.RealmAppendElements(engine.RealmPartOf(cx), unpacked, []heap.Value{heap.Number(1), heap.ObjectValue(cx.Intern("x")), heap.Number(3)}); !ok || n != 203 {
		t.Fatalf("AppendElements(unpacked) = (%d, %t), want (203, true)", n, ok)
	}
	if heap.ObjectRaw(unpacked).IsPacked() {
		t.Error("unpacked: expected boxed storage after appending string")
	}
	if got, ok := heap.ObjectElementAt(unpacked, 201); !ok || got.String() != "x" {
		t.Errorf("unpacked[201] = (%q, %t), want (\"x\", true)", got.String(), ok)
	}
}

func TestIterNextPairPackedNumericArrays(t *testing.T) {
	cx := newTestContext(t)
	v, err := runScript(cx, "iter-next-pair-packed", `
		// Literal numeric pairs (NewArrayOfConstants -> PackedNums).
		let litSum = 0;
		for (const [a, b] of [[1, 2], [3, 4], [5.5, 6.5]]) {
			litSum += a * 10 + b;
		}

		// Explicitly PackedInts and PackedNums pair elements.
		const intPair = [];
		for (let i = 0; i < 200; i++) intPair.push(i + 10);
		const numPair = [];
		for (let i = 0; i < 20; i++) numPair.push(i + 0.5);
		const negZeroPair = [];
		for (let i = 0; i < 20; i++) negZeroPair.push(i === 0 ? -0 : i);

		const pairs = [intPair, numPair, negZeroPair, [7, 8], ["k", "v"], [99]];
		const out = [];
		for (const [a, b] of pairs) {
			out.push([a, b]);
		}

		({
			intPair,
			numPair,
			litSum,
			out0a: out[0][0], out0b: out[0][1],
			out1a: out[1][0], out1b: out[1][1],
			out2NegZero: Object.is(out[2][0], -0), out2b: out[2][1],
			out3a: out[3][0], out3b: out[3][1],
			out4a: out[4][0], out4b: out[4][1],
			out5a: out[5][0], out5bUndef: out[5][1] === undefined,
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	get := func(name wtf8.String) heap.Value {
		return cx.Get(v.Object(), heap.NamedKey(cx.Intern(name)))
	}
	if !heap.ObjectRaw(get("intPair").Object()).IsPackedInts() {
		t.Fatal("intPair is not PackedInts")
	}
	if !heap.ObjectRaw(get("numPair").Object()).IsPackedNums() {
		t.Fatal("numPair is not PackedNums")
	}
	if got := get("litSum").Number(); got != 107.5 {
		t.Errorf("litSum = %v, want 107.5", got)
	}
	if get("out0a").Number() != 10 || get("out0b").Number() != 11 {
		t.Errorf("intPair destructuring = (%v, %v), want (10, 11)", get("out0a").Number(), get("out0b").Number())
	}
	if get("out1a").Number() != 0.5 || get("out1b").Number() != 1.5 {
		t.Errorf("numPair destructuring = (%v, %v), want (0.5, 1.5)", get("out1a").Number(), get("out1b").Number())
	}
	if !heap.ToBoolean(get("out2NegZero")) || get("out2b").Number() != 1 {
		t.Errorf("negZeroPair destructuring = (isNegZero=%v, %v), want (true, 1)", heap.ToBoolean(get("out2NegZero")), get("out2b").Number())
	}
	if get("out3a").Number() != 7 || get("out3b").Number() != 8 {
		t.Errorf("literal pair destructuring = (%v, %v), want (7, 8)", get("out3a").Number(), get("out3b").Number())
	}
	if get("out4a").String() != "k" || get("out4b").String() != "v" {
		t.Errorf("boxed pair destructuring = (%q, %q), want (k, v)", get("out4a").String(), get("out4b").String())
	}
	if get("out5a").Number() != 99 || !heap.ToBoolean(get("out5bUndef")) {
		t.Errorf("short pair destructuring = (%v, undef=%v), want (99, true)", get("out5a").Number(), heap.ToBoolean(get("out5bUndef")))
	}

	// Modified Array.prototype[Symbol.iterator] must bypass the fast path.
	cx2 := newTestContext(t)
	v2, err := runScript(cx2, "iter-next-pair-modified-proto", `
		const origIter = Array.prototype[Symbol.iterator];
		let customCalls = 0;
		const pairs = [[1, 2], [3, 4]];
		Array.prototype[Symbol.iterator] = function () {
			customCalls++;
			if (this === pairs) {
				return origIter.call(this);
			}
			let idx = 0;
			const self = this;
			return {
				next() {
					if (idx < self.length) {
						return { value: self[idx++] * 100, done: false };
					}
					return { value: undefined, done: true };
				}
			};
		};
		let sum = 0;
		for (const [a, b] of pairs) {
			sum += a + b;
		}
		({ sum, customCalls });
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got := cx2.Get(v2.Object(), heap.NamedKey(cx2.Intern("sum"))).Number(); got != 1000 {
		t.Errorf("modified Array.prototype sum = %v, want 1000", got)
	}
	if got := cx2.Get(v2.Object(), heap.NamedKey(cx2.Intern("customCalls"))).Number(); got != 3 {
		t.Errorf("modified Array.prototype customCalls = %v, want 3", got)
	}
}

// TestArrayLiteralPastMaxLength tests that the elements of an array literal past the largest array
// length become properties with string keys, and that a hole there throws a RangeError.
func TestArrayLiteralPastMaxLength(t *testing.T) {
	cx := newTestContext(t)
	check, err := runScript(cx, "check", `(a) => a.length + " " + Object.keys(a).map((k) => k + ":" + a[k]).join()`)
	if err != nil {
		t.Fatal(err)
	}
	isRangeError, err := runScript(cx, "isRangeError", `(e) => e instanceof RangeError`)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := runScript(cx, "pair", `[2, 3]`)
	if err != nil {
		t.Fatal(err)
	}

	a := engine.NewArrayAtMaxLength(cx)
	steps := []struct {
		kind string
		v    heap.Value
	}{
		{kind: "element", v: heap.Number(1)},
		{kind: "spread", v: pair},
		{kind: "spread", v: cx.NewString("ab")},
	}
	for _, s := range steps {
		if thrown, ok := engine.ArrayLiteralStep(cx, a, s.kind, s.v); !ok {
			t.Fatalf("%s: threw %s", s.kind, cx.DisplayString(thrown))
		}
	}
	const want = "4294967295 4294967295:1,4294967296:2,4294967297:3,4294967298:a,4294967299:b"
	if got := string(cx.Call(check.Object(), heap.Undefined, a).String()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	thrown, ok := engine.ArrayLiteralStep(cx, a, "hole", heap.Undefined)
	if ok || !heap.ToBoolean(cx.Call(isRangeError.Object(), heap.Undefined, thrown)) {
		t.Errorf("hole: got %s, want a RangeError", cx.DisplayString(thrown))
	}
}
