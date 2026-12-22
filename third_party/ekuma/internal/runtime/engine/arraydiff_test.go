// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

type arrayStepKind uint8

const (
	// Representation transitions.
	stepSetInt arrayStepKind = iota
	stepSetFloat
	stepSetBoxed
	stepDeleteIdx
	stepSetSparseHigh
	stepSetLength
	stepDefineReadOnlyElem
	stepFreezeLength
	stepPreventExtensions
	stepSeal
	stepFreeze
	stepProtoGetter
	stepProtoLazy

	// Array methods.
	stepPush
	stepPop
	stepShift
	stepUnshift
	stepSplice
	stepToSpliced
	stepSlice
	stepConcat
	stepFill
	stepCopyWithin
	stepReverse
	stepToReversed
	stepSort
	stepToSorted
	stepJoin
	stepIndexOf
	stepIncludes
	stepFlat
	stepJSONStringify

	arrayStepCount
)

type arrayStep struct {
	kind arrayStepKind
	a    int
	b    int
	c    int
}

type arrayScenario struct {
	initKind uint8
	steps    []arrayStep
}

func decodeArrayScenario(data []byte) arrayScenario {
	pos := 0
	nextByte := func() byte {
		if pos >= len(data) {
			return 0
		}
		v := data[pos]
		pos++
		return v
	}
	initKind := nextByte() % 6
	numSteps := 1 + int(nextByte()%12) // 1..12 steps
	steps := make([]arrayStep, numSteps)
	for i := range numSteps {
		steps[i] = arrayStep{
			kind: arrayStepKind(int(nextByte()) % int(arrayStepCount)),
			a:    int(int8(nextByte())),
			b:    int(int8(nextByte())),
			c:    int(int8(nextByte())),
		}
	}
	return arrayScenario{
		initKind: initKind,
		steps:    steps,
	}
}

func randomArrayScenario(rng *rand.Rand) arrayScenario {
	buf := make([]byte, 2+4*12)
	for i := range buf {
		buf[i] = byte(rng.Uint32())
	}
	return decodeArrayScenario(buf)
}

func arrayInitExpr(initKind uint8) string {
	switch initKind % 6 {
	case 0:
		// COW constant literal via helper function (exercises NewArrayOfConstants / sharedElems).
		return "makeCOW()"
	case 1:
		// Packed int32 array.
		return "makePackedInts()"
	case 2:
		// Packed float64 array including -0 and NaN.
		return "makePackedNums()"
	case 3:
		// Boxed heterogeneous array.
		return `[1, "a", null, true, undefined, [2, 3]]`
	case 4:
		// Holey array.
		return `[10, , 30, , 50]`
	default:
		// Empty array.
		return `[]`
	}
}

func arrayValExpr(v int) string {
	switch ((v % 9) + 9) % 9 {
	case 0:
		return "0"
	case 1:
		return "-0"
	case 2:
		return "7"
	case 3:
		return "1.5"
	case 4:
		return "NaN"
	case 5:
		return `"a"`
	case 6:
		return "null"
	case 7:
		return "undefined"
	default:
		return "[1, [2]]"
	}
}

func clampIdx(v int, maxVal int) int {
	if maxVal <= 0 {
		return 0
	}
	r := v % maxVal
	if r < 0 {
		r += maxVal
	}
	return r
}

func relIdx(v int) int {
	return (v % 11) - 5 // -5..5
}

func stepJS(s arrayStep, target string) string {
	switch s.kind {
	case stepSetInt:
		return fmt.Sprintf(`%s[%d] = %d`, target, clampIdx(s.a, 12), s.b)
	case stepSetFloat:
		val := "1.5"
		if s.b%3 == 0 {
			val = "-0"
		} else if s.b%3 == 1 {
			val = "NaN"
		}
		return fmt.Sprintf(`%s[%d] = %s`, target, clampIdx(s.a, 12), val)
	case stepSetBoxed:
		return fmt.Sprintf(`%s[%d] = %s`, target, clampIdx(s.a, 12), arrayValExpr(s.b))
	case stepDeleteIdx:
		return fmt.Sprintf(`delete %s[%d]`, target, clampIdx(s.a, 12))
	case stepSetSparseHigh:
		return fmt.Sprintf(`%s[%d] = %d`, target, 80+clampIdx(s.a, 60), s.b)
	case stepSetLength:
		return fmt.Sprintf(`%s.length = %d`, target, clampIdx(s.a, 14))
	case stepDefineReadOnlyElem:
		return fmt.Sprintf(`Object.defineProperty(%s, %d, {value: %d, writable: false, enumerable: true, configurable: true})`, target, clampIdx(s.a, 8), s.b)
	case stepFreezeLength:
		return fmt.Sprintf(`Object.defineProperty(%s, "length", {writable: false})`, target)
	case stepPreventExtensions:
		return fmt.Sprintf(`Object.preventExtensions(%s)`, target)
	case stepSeal:
		return fmt.Sprintf(`Object.seal(%s)`, target)
	case stepFreeze:
		return fmt.Sprintf(`Object.freeze(%s)`, target)
	case stepProtoGetter:
		return fmt.Sprintf(`Object.setPrototypeOf(%s, protoWithGetter)`, target)
	case stepProtoLazy:
		return fmt.Sprintf(`Object.setPrototypeOf(%s, protoLazy)`, target)

	case stepPush:
		if s.a%3 == 0 {
			return fmt.Sprintf(`Array.prototype.push.call(%s)`, target)
		}
		if s.a%3 == 1 {
			return fmt.Sprintf(`Array.prototype.push.call(%s, %s)`, target, arrayValExpr(s.b))
		}
		return fmt.Sprintf(`Array.prototype.push.call(%s, %s, %s)`, target, arrayValExpr(s.b), arrayValExpr(s.c))
	case stepPop:
		return fmt.Sprintf(`Array.prototype.pop.call(%s)`, target)
	case stepShift:
		return fmt.Sprintf(`Array.prototype.shift.call(%s)`, target)
	case stepUnshift:
		if s.a%3 == 0 {
			return fmt.Sprintf(`Array.prototype.unshift.call(%s)`, target)
		}
		if s.a%3 == 1 {
			return fmt.Sprintf(`Array.prototype.unshift.call(%s, %s)`, target, arrayValExpr(s.b))
		}
		return fmt.Sprintf(`Array.prototype.unshift.call(%s, %s, %s)`, target, arrayValExpr(s.b), arrayValExpr(s.c))
	case stepSplice:
		delCount := clampIdx(s.b, 5)
		if s.c%2 == 0 {
			return fmt.Sprintf(`Array.prototype.splice.call(%s, %d, %d)`, target, relIdx(s.a), delCount)
		}
		return fmt.Sprintf(`Array.prototype.splice.call(%s, %d, %d, %s, %d)`, target, relIdx(s.a), delCount, arrayValExpr(s.c), s.a)
	case stepToSpliced:
		delCount := clampIdx(s.b, 5)
		return fmt.Sprintf(`Array.prototype.toSpliced.call(%s, %d, %d, %s)`, target, relIdx(s.a), delCount, arrayValExpr(s.c))
	case stepSlice:
		if s.c%3 == 0 {
			return fmt.Sprintf(`Array.prototype.slice.call(%s)`, target)
		}
		if s.c%3 == 1 {
			return fmt.Sprintf(`Array.prototype.slice.call(%s, %d)`, target, relIdx(s.a))
		}
		return fmt.Sprintf(`Array.prototype.slice.call(%s, %d, %d)`, target, relIdx(s.a), relIdx(s.b))
	case stepConcat:
		return fmt.Sprintf(`Array.prototype.concat.call(%s, %s, [10, , 20])`, target, arrayValExpr(s.a))
	case stepFill:
		if s.c%2 == 0 {
			return fmt.Sprintf(`Array.prototype.fill.call(%s, %s, %d)`, target, arrayValExpr(s.a), relIdx(s.b))
		}
		return fmt.Sprintf(`Array.prototype.fill.call(%s, %s, %d, %d)`, target, arrayValExpr(s.a), relIdx(s.b), relIdx(s.c))
	case stepCopyWithin:
		return fmt.Sprintf(`Array.prototype.copyWithin.call(%s, %d, %d, %d)`, target, relIdx(s.a), relIdx(s.b), relIdx(s.c))
	case stepReverse:
		return fmt.Sprintf(`Array.prototype.reverse.call(%s)`, target)
	case stepToReversed:
		return fmt.Sprintf(`Array.prototype.toReversed.call(%s)`, target)
	case stepSort:
		if s.a%2 == 0 {
			return fmt.Sprintf(`Array.prototype.sort.call(%s)`, target)
		}
		return fmt.Sprintf(`Array.prototype.sort.call(%s, numCmp)`, target)
	case stepToSorted:
		if s.a%2 == 0 {
			return fmt.Sprintf(`Array.prototype.toSorted.call(%s)`, target)
		}
		return fmt.Sprintf(`Array.prototype.toSorted.call(%s, numCmp)`, target)
	case stepJoin:
		if s.a%2 == 0 {
			return fmt.Sprintf(`Array.prototype.join.call(%s)`, target)
		}
		return fmt.Sprintf(`Array.prototype.join.call(%s, ":")`, target)
	case stepIndexOf:
		return fmt.Sprintf(`Array.prototype.indexOf.call(%s, %s)`, target, arrayValExpr(s.a))
	case stepIncludes:
		return fmt.Sprintf(`Array.prototype.includes.call(%s, %s)`, target, arrayValExpr(s.a))
	case stepFlat:
		return fmt.Sprintf(`Array.prototype.flat.call(%s, %d)`, target, clampIdx(s.a, 3))
	case stepJSONStringify:
		return fmt.Sprintf(`JSON.stringify(%s)`, target)
	default:
		return "undefined"
	}
}

func snapshotArrayState(cx *engine.ExecutionContext, o *heap.Object) string {
	var b strings.Builder
	cx.Run(func() {
		fmt.Fprintf(&b, "len=%d;", heap.ObjectLength(o))
		if d, ok := cx.GetOwnProperty(o, heap.NamedKey(cx.Intern("length"))); ok {
			fmt.Fprintf(&b, "lw=%t;", d.Writable())
		}
		fmt.Fprintf(&b, "ext=%t;", cx.IsExtensible(o))
		keys := cx.OwnKeys(o)
		for _, k := range keys {
			if k.IsSymbol() {
				continue
			}
			ks := string(cx.KeyString(k))
			if ks == "length" {
				continue
			}
			if d, ok := cx.GetOwnProperty(o, k); ok {
				if d.IsAccessor() {
					fmt.Fprintf(&b, "%s:<acc>(e=%t,c=%t);", ks, d.Enumerable(), d.Configurable())
				} else {
					valStr := snapshotValue(cx, d.Value(), map[*heap.Object]int{}, 0)
					fmt.Fprintf(&b, "%s:%s(w=%t,e=%t,c=%t);", ks, valStr, d.Writable(), d.Enumerable(), d.Configurable())
				}
			}
		}
	})
	return b.String()
}

func runArrayDiffScenario(t testing.TB, sc arrayScenario) {
	t.Helper()
	cx := newDiffContext(t)

	const prelude = `
		function makeCOW() { return [1, 2, 3, 4]; }
		function makePackedInts() {
			const a = [];
			for (let i = 0; i < 128; i++) a.push(i);
			return a;
		}
		function makePackedNums() {
			const a = [];
			for (let i = 0; i < 36; i++) a.push(i === 1 ? -0 : (i === 3 ? NaN : i + 0.5));
			return a;
		}
		function numCmp(a, b) {
			const x = Number(a), y = Number(b);
			if (Number.isNaN(x) && Number.isNaN(y)) return 0;
			if (Number.isNaN(x)) return 1;
			if (Number.isNaN(y)) return -1;
			return x - y;
		}
		const protoWithGetter = Object.create(Array.prototype);
		Object.defineProperty(protoWithGetter, 1, {
			get() { return 42; },
			enumerable: true,
			configurable: true,
		});
		const protoLazy = Object.create(Map.prototype);
		var fastArr, refBase, refArr;
	`
	initSrc := fmt.Sprintf("%s\nfastArr = %s;\nrefBase = %s;\nrefArr = new Proxy(refBase, {});\n[fastArr, refBase];",
		prelude, arrayInitExpr(sc.initKind), arrayInitExpr(sc.initKind))

	uInit, err := engine.ParseUnboundScript(nil, "arraydiff_init.js", initSrc)
	if err != nil {
		t.Fatalf("ParseUnboundScript(init) failed: %v\nsource:\n%s", err, initSrc)
	}
	pairVal, _, err := cx.BindScript(uInit).ScriptEvaluation()
	if err != nil {
		t.Fatalf("init eval failed: %v\nsource:\n%s", err, initSrc)
	}
	var fastObj, refBaseObj *heap.Object
	cx.Run(func() {
		fastObj = heap.ValueRawObject(cx.Get(heap.ValueRawObject(pairVal), heap.IndexKey(0)))
		refBaseObj = heap.ValueRawObject(cx.Get(heap.ValueRawObject(pairVal), heap.IndexKey(1)))
	})
	heap.ObjectCheckArrayInvariants(fastObj)

	var trace strings.Builder
	fmt.Fprintf(&trace, "init=%s\n", arrayInitExpr(sc.initKind))

	for idx, st := range sc.steps {
		fastExpr := stepJS(st, "fastArr")
		refExpr := stepJS(st, "refArr")
		fmt.Fprintf(&trace, "step %d: %s\n", idx, fastExpr)

		execOne := func(expr string) (heap.Value, error) {
			src := fmt.Sprintf(`(function() { "use strict"; return (%s); })();`, expr)
			u, err := engine.ParseUnboundScript(nil, "step.js", src)
			if err != nil {
				t.Fatalf("ParseUnboundScript(step %d) failed: %v\nsource:\n%s", idx, err, src)
			}
			v, _, evalErr := cx.BindScript(u).ScriptEvaluation()
			return v, evalErr
		}

		fastVal, fastErr := execOne(fastExpr)
		refVal, refErr := execOne(refExpr)

		// Under -tags=ekumavalidate, verify internal storage invariants after every step.
		checkInv := func(o *heap.Object, label string) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("step %d %s invariant panic: %v\ntrace:\n%s", idx, label, r, trace.String())
				}
			}()
			heap.ObjectCheckArrayInvariants(o)
		}
		checkInv(fastObj, "fastArr")
		if fastErr == nil && fastVal.IsObject() && heap.ObjectKind(heap.ValueRawObject(fastVal)) == heap.KindArray {
			checkInv(heap.ValueRawObject(fastVal), "result")
		}

		// Compare return values (normalizing refArr proxy back to refBase when a method returns `this`).
		if refErr == nil && refVal.IsObject() && heap.ObjectClass(heap.ValueRawObject(refVal)) == heap.ClassProxy {
			refVal = heap.RawObjectValue(refBaseObj)
		}
		gotFast := snapshotOutcome(cx, fastVal, fastErr)
		gotRef := snapshotOutcome(cx, refVal, refErr)
		if gotFast != gotRef {
			t.Fatalf("step %d return mismatch:\n  fast: %s\n  ref:  %s\ntrace:\n%s", idx, gotFast, gotRef, trace.String())
		}

		fastState := snapshotArrayState(cx, fastObj)
		refState := snapshotArrayState(cx, refBaseObj)
		if fastState != refState {
			t.Fatalf("step %d array state mismatch:\n  fast: %s\n  ref:  %s\ntrace:\n%s", idx, fastState, refState, trace.String())
		}
	}
}

func TestArrayRepresentationDifferential(t *testing.T) {
	curated := []struct {
		name string
		sc   arrayScenario
	}{
		{
			name: "COWLiteralMutateAndSplice",
			sc: arrayScenario{
				initKind: 0,
				steps: []arrayStep{
					{kind: stepPush, a: 1, b: 2},
					{kind: stepShift},
					{kind: stepSplice, a: 1, b: 1, c: 3},
					{kind: stepReverse},
					{kind: stepJSONStringify},
				},
			},
		},
		{
			name: "PackedIntsToNumsToBoxedToSparse",
			sc: arrayScenario{
				initKind: 1,
				steps: []arrayStep{
					{kind: stepSetFloat, a: 2, b: 0},
					{kind: stepSort, a: 1},
					{kind: stepSetBoxed, a: 4, b: 5},
					{kind: stepDeleteIdx, a: 1},
					{kind: stepSetSparseHigh, a: 5, b: 9},
					{kind: stepSlice, a: 0, b: 6, c: 2},
					{kind: stepCopyWithin, a: 1, b: 0, c: 4},
					{kind: stepJSONStringify},
				},
			},
		},
		{
			name: "FrozenLengthAndSealedMutations",
			sc: arrayScenario{
				initKind: 2,
				steps: []arrayStep{
					{kind: stepFreezeLength},
					{kind: stepPush, a: 1, b: 2},
					{kind: stepPop},
					{kind: stepShift},
					{kind: stepUnshift, a: 1, b: 3},
					{kind: stepFill, a: 2, b: 0, c: 3},
					{kind: stepSeal},
					{kind: stepDeleteIdx, a: 0},
					{kind: stepReverse},
				},
			},
		},
		{
			name: "PrototypeGetterAndLazyProto",
			sc: arrayScenario{
				initKind: 4,
				steps: []arrayStep{
					{kind: stepProtoGetter},
					{kind: stepJoin, a: 1},
					{kind: stepIndexOf, a: 2},
					{kind: stepIncludes, a: 4},
					{kind: stepToReversed},
					{kind: stepToSorted, a: 0},
					{kind: stepToSpliced, a: 1, b: 1, c: 5},
					{kind: stepFlat, a: 2},
					{kind: stepProtoLazy},
					{kind: stepConcat, a: 3},
					{kind: stepJSONStringify},
				},
			},
		},
		{
			name: "FreezeAndPreventExtensions",
			sc: arrayScenario{
				initKind: 3,
				steps: []arrayStep{
					{kind: stepDefineReadOnlyElem, a: 1, b: 99},
					{kind: stepPreventExtensions},
					{kind: stepPush, a: 1, b: 1},
					{kind: stepFreeze},
					{kind: stepSort, a: 0},
					{kind: stepCopyWithin, a: 0, b: 1, c: 3},
					{kind: stepIncludes, a: 5},
				},
			},
		},
	}

	for _, tc := range curated {
		t.Run(tc.name, func(t *testing.T) {
			runArrayDiffScenario(t, tc.sc)
		})
	}

	rng := rand.New(rand.NewPCG(0x1a2b3c4d, 0x5e6f7a8b))
	for i := range 120 {
		sc := randomArrayScenario(rng)
		runArrayDiffScenario(t, sc)
		if t.Failed() {
			t.Fatalf("failed on generated scenario #%d", i)
		}
	}
}

func FuzzArrayRepresentationDifferential(f *testing.F) {
	f.Add([]byte{0, 4, byte(stepPush), 1, 2, 0, byte(stepPop), 0, 0, 0, byte(stepReverse), 0, 0, 0, byte(stepJSONStringify), 0, 0, 0})
	f.Add([]byte{1, 5, byte(stepSetFloat), 2, 0, 0, byte(stepDeleteIdx), 1, 0, 0, byte(stepProtoGetter), 0, 0, 0, byte(stepSort), 1, 0, 0, byte(stepJoin), 1, 0, 0})
	f.Add([]byte{4, 4, byte(stepFreezeLength), 0, 0, 0, byte(stepSplice), 1, 2, 3, byte(stepShift), 0, 0, 0, byte(stepFill), 3, 0, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		sc := decodeArrayScenario(data)
		runArrayDiffScenario(t, sc)
	})
}
