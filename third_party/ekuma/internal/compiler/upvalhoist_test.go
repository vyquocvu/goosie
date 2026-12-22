// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func compileScriptForTest(t *testing.T, src string) *bytecode.Func {
	t.Helper()
	prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	f, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatalf("CompileScript: %v", err)
	}
	return f
}

func countOp(code []bytecode.Instr, op bytecode.Opcode) int {
	n := 0
	for _, in := range code {
		if in.Op == op {
			n++
		}
	}
	return n
}

func TestUpvalLoopHoist(t *testing.T) {
	testCases := []struct {
		name     string
		src      string
		wantGets int
	}{
		{
			name:     "ByValue upvalue hoisted even with calls and member access",
			src:      `function outer(n, arr, fn) { function inner() { let s = 0; for (let i = 0; i < n; i++) { s += arr[i] + fn(n); } return s; } return inner; }`,
			wantGets: 3, // n, arr, fn each loaded once before the loop
		},
		{
			name:     "mutable upvalue not hoisted in call-free member-free loop",
			src:      `function outer() { var n = 10; function setN(v) { n = v; } function inner() { let s = 0; for (let i = 0; i < n; i++) { s += i + n; } return s; } return [setN, inner]; }`,
			wantGets: 3, // n loaded in entry test, body, and back-edge test
		},
		{
			name:     "mutable upvalue not hoisted when written in loop",
			src:      `function outer() { var n = 10; function inner() { for (let i = 0; i < n; i++) { n--; } } return inner; }`,
			wantGets: 2, // n loaded in entry test and back-edge test
		},
		{
			name:     "mutable upvalue not hoisted when loop has member access",
			src:      `function outer() { var n = 10; function setN(v) { n = v; } function inner(arr) { let s = 0; for (let i = 0; i < n; i++) { s += arr[i]; } return s; } return [setN, inner]; }`,
			wantGets: 2, // n not hoisted because arr[i] could invoke a getter
		},
		{
			name:     "mutable upvalue not hoisted when loop has call",
			src:      `function outer() { var n = 10; function setN(v) { n = v; } function inner(f) { for (let i = 0; i < n; i++) { f(); } } return [setN, inner]; }`,
			wantGets: 2,
		},
		{
			name:     "upvalue not hoisted with eval in loop",
			src:      `function outer(n) { function inner() { for (let i = 0; i < n; i++) { eval(""); } } return inner; }`,
			wantGets: 2, // n not hoisted because loop contains eval
		},
		{
			name:     "ByValue let upvalue hoisted via OpGetUpval",
			src:      `function outer() { let n = 5; return function inner() { for (let i = 0; i < n; i++) {} }; }`,
			wantGets: 1,
		},
		{
			name:     "ByValue const upvalue in body hoisted via OpGetUpval",
			src:      `function outer() { const n = 5; return function inner(m) { let s = 0; for (let i = 0; i < m; i++) { s += n; } return s; }; }`,
			wantGets: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileScriptForTest(t, tc.src)
			inner := findFunc(f, "inner")
			if inner == nil {
				t.Fatal("inner function not found")
			}
			if got := countOp(inner.Code, bytecode.OpGetUpval); got != tc.wantGets {
				t.Errorf("OpGetUpval count = %d, want %d", got, tc.wantGets)
			}
		})
	}
}

func TestTDZUpvalHoistCheck(t *testing.T) {
	// Initialized ByValue let upval in body: proven initialized, so hoisted as OpGetUpval with no TDZ check.
	f1 := compileScriptForTest(t, `function outer() { let n = 5; return function inner(m) { let s = 0; for (let i = 0; i < m; i++) { s += n; } return s; }; }`)
	inner1 := findFunc(f1, "inner")
	if got := countOp(inner1.Code, bytecode.OpGetUpvalChecked); got != 0 {
		t.Errorf("body-only initialized ByValue let upval: OpGetUpvalChecked count = %d, want 0", got)
	}
	if got := countOp(inner1.Code, bytecode.OpGetUpval); got != 1 {
		t.Errorf("body-only initialized ByValue let upval: OpGetUpval count = %d, want 1 (hoisted)", got)
	}

	// Initialized ByValue let upval in test: hoisted once before loopStart as OpGetUpval.
	f2 := compileScriptForTest(t, `function outer() { let n = 5; return function inner() { for (let i = 0; i < n; i++) {} }; }`)
	inner2 := findFunc(f2, "inner")
	if got := countOp(inner2.Code, bytecode.OpGetUpvalChecked); got != 0 {
		t.Errorf("test-evaluated initialized ByValue let upval: OpGetUpvalChecked count = %d, want 0", got)
	}
	if got := countOp(inner2.Code, bytecode.OpGetUpval); got != 1 {
		t.Errorf("test-evaluated initialized ByValue let upval: OpGetUpval count = %d, want 1 (hoisted)", got)
	}

	// Non-ByValue TDZ upval (hoisted function declaration before let): must NOT be hoisted even when in test.
	f3 := compileScriptForTest(t, `function outer() { function inner() { for (let i = 0; i < n; i++) {} } let n = 5; return inner; }`)
	inner3 := findFunc(f3, "inner")
	if got := countOp(inner3.Code, bytecode.OpGetUpvalChecked); got != 2 {
		t.Errorf("non-ByValue TDZ upval: OpGetUpvalChecked count = %d, want 2 (unhoisted)", got)
	}
}

func TestMulSubAndAddGetIndexFusion(t *testing.T) {
	f := compileScriptForTest(t, `
		function mulSub(a, b, c) { return a - b * c; }
		function addGetIndex(arr, i, off) { return arr[i + off]; }
		function subAssignIndex(arr, i, x) { arr[i] -= x; arr[i] -= 5; arr[0] -= x; }
	`)

	if fn := findFunc(f, "mulSub"); countOp(fn.Code, bytecode.OpMulSub) != 1 {
		t.Errorf("mulSub: OpMulSub count = %d, want 1", countOp(fn.Code, bytecode.OpMulSub))
	}

	addFn := findFunc(f, "addGetIndex")
	foundAddFuse := false
	for pc, in := range addFn.Code {
		if in.Op == bytecode.OpAdd && in.FuseNext() && pc+1 < len(addFn.Code) && addFn.Code[pc+1].Op == bytecode.OpGetIndex {
			foundAddFuse = true
		}
	}
	if !foundAddFuse {
		t.Errorf("addGetIndex: expected OpAdd with FuseNext followed by OpGetIndex")
	}

	subFn := findFunc(f, "subAssignIndex")
	compoundCount := 0
	for _, in := range subFn.Code {
		if (in.Op == bytecode.OpGetIndex || in.Op == bytecode.OpGetIndexInt) && in.FuseCompound() {
			compoundCount++
		}
	}
	if compoundCount != 3 {
		t.Errorf("subAssignIndex: FuseCompound count = %d, want 3", compoundCount)
	}
}

func TestHoistLoopUpvalsNoShadowOvercapture(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantUpvals int
	}{
		{
			name:       "block const shadows outer const",
			src:        `function outer() { const x = 1; return function inner() { for (let i = 0; i < 10; i++) { { const x = 2; use(x); } } }; }`,
			wantUpvals: 0,
		},
		{
			name:       "block let shadows outer mutable let",
			src:        `function outer() { let x = 1; x = 2; return function inner() { for (let i = 0; i < 10; i++) { { let x = 3; use(x); } } }; }`,
			wantUpvals: 0,
		},
		{
			name:       "catch param shadows outer const",
			src:        `function outer() { const x = 1; return function inner() { for (let i = 0; i < 10; i++) { try { f(); } catch (x) { use(x); } } }; }`,
			wantUpvals: 0,
		},
		{
			name:       "switch block let shadows outer const",
			src:        `function outer() { const x = 1; return function inner() { for (let i = 0; i < 10; i++) { switch (i) { case 0: let x = 2; use(x); } } }; }`,
			wantUpvals: 0,
		},
		{
			name:       "switch discriminant still captures outer const",
			src:        `function outer() { const x = 1; return function inner() { for (let i = 0; i < 10; i++) { switch (x) { case 0: let x = 2; use(x); } } }; }`,
			wantUpvals: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileScriptForTest(t, tc.src)
			inner := findFunc(f, "inner")
			if inner == nil {
				t.Fatal("inner function not found")
			}
			if got := len(inner.Upvals); got != tc.wantUpvals {
				t.Errorf("Upvals count = %d, want %d", got, tc.wantUpvals)
			}
		})
	}
}

func TestCopyScratchCleanAfterCancelPanic(t *testing.T) {
	// Build a function with many closures/candidates so copy elimination crosses poll steps.
	var src strings.Builder
	src.WriteString("function outer() {\n")
	for i := range 200 {
		src.WriteString("  let v")
		src.WriteString(strconv.Itoa(i))
		src.WriteString(" = ")
		src.WriteString(strconv.Itoa(i))
		src.WriteString("; v")
		src.WriteString(strconv.Itoa(i))
		src.WriteString(" = ")
		src.WriteString(strconv.Itoa(i + 1))
		src.WriteString(";\n")
	}
	src.WriteString("  let fns = [];\n")
	for i := range 200 {
		src.WriteString("  fns.push(() => v")
		src.WriteString(strconv.Itoa(i))
		src.WriteString(");\n")
	}
	src.WriteString("  return fns;\n}\n")

	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	followUp, err := parser.ParseScript(`function g(a, b) { b = 2; return function inner() { return a + b; }; }`, parser.Options{})
	if err != nil {
		t.Fatalf("ParseScript followUp: %v", err)
	}

	sawCancel := false
	for limit := 1; limit <= 50; limit++ {
		cancelled, checkedPtrs, runFuncs, followFn := compiler.CancelCompileScratch(prog, limit, followUp)
		if checkedPtrs != 0 {
			t.Errorf("limit=%d: copyScratch.checked retained %d pointers after unwind", limit, checkedPtrs)
		}
		if runFuncs != 0 {
			t.Errorf("limit=%d: copyScratch.runs retained %d funcs after unwind", limit, runFuncs)
		}
		inner := findFunc(followFn, "inner")
		if inner == nil || len(inner.Upvals) != 2 {
			t.Fatalf("limit=%d: followUp inner upvals = %v, want 2", limit, inner)
		}
		if !inner.Upvals[0].ByValue || !inner.Upvals[1].ByValue {
			t.Errorf("limit=%d: followUp ByValue = [%v, %v], want [true, true]", limit, inner.Upvals[0].ByValue, inner.Upvals[1].ByValue)
		}
		if cancelled {
			sawCancel = true
		} else {
			break
		}
	}
	if !sawCancel {
		t.Errorf("expected at least one cancelled compilation")
	}
}

func TestUpvalByValueRepeatedReads(t *testing.T) {
	testCases := []struct {
		name     string
		src      string
		wantGets int
	}{
		{
			name:     "const repeated reads",
			src:      `function outer() { const x = 1; return function inner() { return x + x + x; }; }`,
			wantGets: 3,
		},
		{
			name:     "let repeated reads",
			src:      `function outer() { let x = 1; return function inner() { return x + x + x; }; }`,
			wantGets: 3,
		},
		{
			name:     "class repeated reads",
			src:      `function outer() { class C {} return function inner() { return C === C && C !== null; }; }`,
			wantGets: 3,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileScriptForTest(t, tc.src)
			if err := f.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			inner := findFunc(f, "inner")
			if inner == nil {
				t.Fatal("inner function not found")
			}
			if got := countOp(inner.Code, bytecode.OpGetUpvalChecked); got != 0 {
				t.Errorf("OpGetUpvalChecked count = %d, want 0", got)
			}
			if got := countOp(inner.Code, bytecode.OpGetUpval); got != tc.wantGets {
				t.Errorf("OpGetUpval count = %d, want %d", got, tc.wantGets)
			}
		})
	}

	t.Run("read before unhoisted loop preserves OpInc+OpGetUpval+OpLoopLt fusion", func(t *testing.T) {
		src := `function outer() {
			const n = 10;
			return function inner() {
				let s = n;
				for (let i = 0; i < n; i++) {
					s += i;
					if (false) {
						with ({}) {}
					}
				}
				return s;
			};
		}`
		f := compileScriptForTest(t, src)
		if err := f.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		inner := findFunc(f, "inner")
		if inner == nil {
			t.Fatal("inner function not found")
		}
		if got := countOp(inner.Code, bytecode.OpGetUpvalChecked); got != 0 {
			t.Errorf("OpGetUpvalChecked count = %d, want 0", got)
		}
		if got := countOp(inner.Code, bytecode.OpGetUpval); got != 3 {
			t.Errorf("OpGetUpval count = %d, want 3", got)
		}
		foundTriple := false
		for pc := 0; pc+2 < len(inner.Code); pc++ {
			if inner.Code[pc].Op == bytecode.OpInc &&
				inner.Code[pc].FuseCompound() &&
				inner.Code[pc+1].Op == bytecode.OpGetUpval &&
				inner.Code[pc+2].Op == bytecode.OpLoopLt {
				foundTriple = true
				break
			}
		}
		if !foundTriple {
			t.Errorf("expected OpInc(FuseCompound) + OpGetUpval + OpLoopLt triple fusion")
		}
	})
}

func TestUpvalByValueMultiLevel(t *testing.T) {
	testCases := []struct {
		name     string
		src      string
		wantGets int
	}{
		{
			name:     "const repeated reads through mid",
			src:      `function outer() { const x = 1; return function mid() { return function inner() { return x + x + x; }; }; }`,
			wantGets: 3,
		},
		{
			name:     "let already captured by mid",
			src:      `function outer() { let x = 1; return function mid() { const y = x; return function inner() { return x + x; }; }; }`,
			wantGets: 2,
		},
		{
			name:     "const and let hoisted out of inner loop",
			src:      `function outer() { const n = 5; let k = 2; return function mid() { return function inner() { let s = 0; for (let i = 0; i < n; i++) { s += k; } return s; }; }; }`,
			wantGets: 2,
		},
		{
			name:     "const captured by mid hoisted out of inner loop",
			src:      `function outer() { const n = 5; return function mid() { const m = n; return function inner() { let s = 0; for (let i = 0; i < n; i++) { s += i; } return s; }; }; }`,
			wantGets: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileScriptForTest(t, tc.src)
			if err := f.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			mid := findFunc(f, "mid")
			inner := findFunc(f, "inner")
			if mid == nil || inner == nil {
				t.Fatalf("mid=%v inner=%v, want both", mid, inner)
			}
			for i, u := range mid.Upvals {
				if !u.Local || !u.ByValue {
					t.Errorf("mid.Upvals[%d] = %+v, want Local=true ByValue=true", i, u)
				}
			}
			for i, u := range inner.Upvals {
				if u.Local || u.ByValue {
					t.Errorf("inner.Upvals[%d] = %+v, want Local=false ByValue=false", i, u)
				}
			}
			if got := countOp(inner.Code, bytecode.OpGetUpvalChecked); got != 0 {
				t.Errorf("OpGetUpvalChecked count = %d, want 0", got)
			}
			if got := countOp(inner.Code, bytecode.OpGetUpval); got != tc.wantGets {
				t.Errorf("OpGetUpval count = %d, want %d", got, tc.wantGets)
			}
		})
	}
}

func TestUpvalTDZHoistedMultiLevel(t *testing.T) {
	src := `function outer() {
		function mid() {
			function inner() {
				let s = x + x;
				for (let i = 0; i < x; i++) {
					s += x;
				}
				return s;
			}
			return inner;
		}
		let threw = false;
		try {
			mid()();
		} catch (e) {
			threw = e instanceof ReferenceError;
		}
		let x = 5;
		return threw && mid()() === 35;
	}
	outer();`

	f := compileScriptForTest(t, src)
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	inner := findFunc(f, "inner")
	if inner == nil {
		t.Fatal("inner function not found")
	}
	if got := countOp(inner.Code, bytecode.OpGetUpval); got != 0 {
		t.Errorf("OpGetUpval count = %d, want 0", got)
	}
	if got := countOp(inner.Code, bytecode.OpGetUpvalChecked); got != 5 {
		t.Errorf("OpGetUpvalChecked count = %d, want 5", got)
	}

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s := cx.NewScript(f)
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation: %v", err)
	}
	if got := string(cx.ToString(v)); got != "true" {
		t.Errorf("outer() = %q, want %q", got, "true")
	}
}

func TestHoistLoopUpvalsClassExtendsOwnName(t *testing.T) {
	prog, err := parser.ParseScript(`
		function outer() {
			let x = 1;
			return function inner() {
				for (let i = 0; i < 1; i++) {
					let C = class x extends x {};
					void C;
				}
			};
		}
	`, parser.Options{})
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	f, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatalf("CompileScript: %v", err)
	}
	inner := findFunc(f, "inner")
	if inner == nil {
		t.Fatal("function inner not found")
	}
	if len(inner.Upvals) != 0 {
		t.Errorf("inner captured %d upvalues, want 0 (class extends own name must not hoist outer binding)", len(inner.Upvals))
	}
}
