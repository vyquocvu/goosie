// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// TestAppend tests which appends to a local variable become OpAppends or OpAppendKs: those whose
// variable no code can read without a seal of its register first. The others append a string
// constant with an OpConcatK.
func TestAppend(t *testing.T) {
	testCases := []struct {
		name string

		// src declares a function f.
		src string

		// appends is the number of OpAppend and OpAppendK instructions of f, and concats the
		// number of its OpConcatK instructions.
		appends int
		concats int
		selfAdd bool
	}{
		{
			name:    "compound assignment",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) r += "x"; return r; }`,
			appends: 1,
		},
		{
			name:    "addition",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) r = r + "x"; return r; }`,
			appends: 1,
		},
		{
			name:    "parameter",
			src:     `function f(n, r) { for (var i = 0; i < n; i++) r += "x"; g = r; }`,
			appends: 1,
		},
		{
			name:    "parameter with a rest parameter",
			src:     `function f(r, ...rest) { for (var i = 0; i < rest.length; i++) r += "x"; return r; }`,
			appends: 1,
		},
		{
			name:    "appended variable",
			src:     `function f(n, x) { var r = ""; for (var i = 0; i < n; i++) { r += "x"; r += x; } return r; }`,
			appends: 2,
		},
		{
			name:    "number appended after a string",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) { r += "x"; r += 1; r = r + 2; } return r; }`,
			appends: 3,
		},
		{
			name:    "read into a variable",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { r += "x"; if (i % 2) s = r; } return s; }`,
			appends: 1,
		},
		{
			name:    "read as an operand",
			src:     `function f(n) { var r = "", s = 0; for (var i = 0; i < n; i++) { r += "x"; s += r.length; } return s; }`,
			appends: 1,
		},
		{
			name:    "method receiver",
			src:     `function f(n) { var r = "", s = ""; for (var i = 0; i < n; i++) { r += "x"; if (i % 2) s = r.slice(1); } return s; }`,
			appends: 1,
		},
		{
			name:    "global store",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) { r += "x"; if (i % 2) g = r; } }`,
			appends: 1,
		},
		{
			name:    "string chain",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { r += "x"; if (i % 2) s = "<" + r + ">"; } return s; }`,
			appends: 1,
		},
		{
			name:    "value of the append",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { r += "x"; s = (r += "y"); } return s; }`,
			appends: 2,
		},
		{
			name:    "other compound assignment",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) { r += "x"; if (i % 2) r -= 0; } return r; }`,
			appends: 1,
		},
		{
			name:    "chained self store",
			src:     `function f(n, o) { var s = ""; for (var i = 0; i < n; i++) { s += "x"; if (i % 2) s = o.p = s; } return s; }`,
			appends: 1,
		},
		{
			name:    "string-initialized variable appended with unknown value",
			src:     `function f(n, x) { var r = ""; for (var i = 0; i < n; i++) r += x; return r; }`,
			appends: 1,
		},
		{
			name: "numeric accumulator appended with unknown value",
			src:  `function f(n, x) { var r = 0; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "uninitialized variable appended with unknown value",
			src:  `function f(n, x) { var r; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "string-initialized variable reassigned number",
			src:  `function f(n, x) { var r = ""; r = 0; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "string-initialized variable with compound subtract",
			src:  `function f(n, x) { var r = ""; r -= 1; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "string-initialized variable with logical assign number",
			src:  `function f(n, x) { var r = ""; r ||= 5; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name:    "string-initialized variable overwritten by array destructuring",
			src:     `function f(n, x) { var r = ""; [r] = [0]; for (var i = 0; i < n; i++) r += x; return r; }`,
			appends: 1,
		},
		{
			name:    "string-initialized variable overwritten by object destructuring",
			src:     `function f(n, x, o) { var r = ""; ({r} = o); for (var i = 0; i < n; i++) r += x; return r; }`,
			appends: 1,
		},
		{
			name: "string-initialized variable incremented",
			src:  `function f(n, x) { var r = ""; r++; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name:    "string-initialized variable overwritten by for-of",
			src:     `function f(n, x, a) { var r = ""; for (r of a) {} for (var i = 0; i < n; i++) r += x; return r; }`,
			appends: 1,
		},
		{
			name:    "string-initialized variable overwritten by for-in",
			src:     `function f(n, x, o) { var r = ""; for (r in o) {} for (var i = 0; i < n; i++) r += x; return r; }`,
			appends: 1,
		},
		{
			name: "number-initialized variable with conditional string assign",
			src:  `function f(n, x) { var r = 0; if (n < 0) r = ""; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "let number-initialized variable with conditional string assign",
			src:  `function f(n, x) { let r = 0; if (n < 0) r = ""; for (let i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "string-initialized variable with chained property store of number",
			src:  `function f(n, x, o) { var r = ""; r = o.p = 0; for (var i = 0; i < n; i++) r += x; return r; }`,
		},
		{
			name: "string-initialized variable reassigned number after append",
			src:  `function f(n, x) { var r = ""; for (var i = 0; i < n; i++) { r += x; if (i < 0) r = 0; } return r; }`,
		},
		{
			name:    "string-initialized variable trimmed after loop",
			src:     `function f(s) { let out = ""; for (let i = 0; i < s.length; i++) out += s[i]; out = out.trim(); return out; }`,
			appends: 1,
		},
		{
			name:    "string-initialized variable reassigned other after loop",
			src:     `function f(s, other) { let out = ""; for (let i = 0; i < s.length; i++) out += s[i]; out = other; return out; }`,
			appends: 1,
		},
		{
			name:    "string-initialized variable converted with String before loop",
			src:     `function f(s) { let out = ""; out = String(out); for (let i = 0; i < s.length; i++) out += s[i]; return out; }`,
			appends: 1,
		},
		{
			name:    "nested function",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) r += "x"; return () => r; }`,
			concats: 1,
		},
		{
			name:    "addition in a nested function",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) r = r + "x"; return () => r; }`,
			concats: 1,
		},
		{
			name:    "parameter of a function that uses arguments",
			src:     `function f(r) { for (var i = 0; i < arguments.length; i++) r += "x"; return r; }`,
			concats: 1,
		},
		{
			name:    "direct eval",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) r += "x"; return eval("r"); }`,
			concats: 1,
		},
		{
			name:    "with statement",
			src:     `function f(n, o) { var r = ""; for (var i = 0; i < n; i++) r += "x"; with (o) { g = r; } }`,
			concats: 1,
		},
		{
			name:    "read before every append in a loop",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { s = r; r += "x"; } return s; }`,
			concats: 1,
		},
		{
			name:    "read after every append in a loop",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { r += "x"; s = r; } return s; }`,
			concats: 1,
		},
		{
			name:    "conditional read before the append in a loop",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { if (i % 2) s = r; r += "x"; } return s; }`,
			appends: 1,
		},
		{
			name:    "read after a write before the append in a loop",
			src:     `function f(n) { var r, s; for (var i = 0; i < n; i++) { r = "<"; s = r; r += "x"; } return s; }`,
			concats: 1,
		},
		{
			name:    "read in a handler before the append",
			src:     `function f(n) { var r = "", s; for (var i = 0; i < n; i++) { try { h(); } catch (e) { s = r; } r += "x"; } return s; }`,
			appends: 1,
		},
		{
			name:    "bindings that share a register",
			src:     `function f(n, s) { for (var i = 0; i < n; i++) { { let r = ""; r += "a"; r += s; g = r; } { let t = ""; for (var j = 0; j < 2; j++) { g = t; t += "x"; } } } }`,
			appends: 3,
		},
		{
			name:    "self append",
			src:     `function f(n) { var r = ""; for (var i = 0; i < n; i++) { r += "x"; r += r; } return r; }`,
			concats: 1,
			selfAdd: true,
		},
		{
			name:    "unsealable read after OpMulAdd",
			src:     `function f(n, a, b) { var r = "", t; for (var i = 0; i < n; i++) { r += "x"; t = r + a * b; } return t; }`,
			concats: 1,
		},
		{
			name:    "unsealable read after OpPostIncGetIndex",
			src:     `function f(n) { var r = "", t; for (var i = 0; i < n; ) { r += "x"; t = r[i++]; } return t; }`,
			concats: 1,
		},
		{
			name:    "continue out of a block",
			src:     `function f(n) { for (var i = 0; i < n; i++) { let t = ""; for (var j = 0; j < n; j++) t += "x"; if (i % 2) { t += "y"; continue; } g = t; } }`,
			appends: 2,
		},
		{
			name:    "appends outside loops",
			src:     `function f(k) { var s = "<"; s += k; s += ">"; s = "(" + s; return s; }`,
			concats: 1,
		},
		{
			name:    "top-level code",
			src:     `{ let r = ""; for (let i = 0; i < 3; i++) r += "x"; g = r; } function f() {}`,
			concats: 1,
		},
	}
	for _, tc := range testCases {
		prog, err := parser.ParseScript(wtf8.String(tc.src), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		s, err := compiler.CompileScript(nil, prog, "test.js")
		if err != nil {
			t.Fatal(err)
		}
		f := findFunc(s, "f")
		if strings.HasPrefix(tc.src, "{") {
			f = s
		}
		if got, want := countOps(f, bytecode.OpAppend)+countOps(f, bytecode.OpAppendK), tc.appends; got != want {
			var b strings.Builder
			f.Disassemble(&b)
			t.Errorf("%s: OpAppend and OpAppendK instructions: got %d, want %d\n%s", tc.name, got, want, b.String())
		}
		// An OpAppend that became an OpAdd still adds the value to the variable.
		if !tc.selfAdd {
			for _, in := range f.Code {
				if in.Op == bytecode.OpAdd && in.A == in.B && in.B == in.C {
					t.Errorf("%s: %s r%d, r%d, r%d", tc.name, in.Op, in.A, in.B, in.C)
				}
			}
		}
		if got, want := countOps(f, bytecode.OpConcatK), tc.concats; got != want {
			var b strings.Builder
			f.Disassemble(&b)
			t.Errorf("%s: OpConcatK instructions: got %d, want %d\n%s", tc.name, got, want, b.String())
		}
	}
}

// TestAppendSeals tests that every read of a variable with OpAppends that can see a string that
// an OpAppend left follows an OpSeal of the variable, and that the OpAppend keeps the position of
// the assignment.
func TestAppendSeals(t *testing.T) {
	const src = `function f(n) {
	var r = "";
	for (var i = 0; i < n; i++) {
		r += "x";
		if (i % 2) h(r);
	}
	return r;
}`
	prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(s, "f")
	var r int32 = -1
	for pc, in := range f.Code {
		if in.Op == bytecode.OpAppendK {
			r = in.A
			if got, want := f.SourceOffset(pc), int32(strings.Index(src, `r += "x"`)); got != want {
				t.Errorf("source offset of OpAppendK: got %d, want %d", got, want)
			}
		}
	}
	if r < 0 {
		t.Fatal("no OpAppendK")
	}
	var reads, sealedReads int
	for pc, in := range f.Code {
		if in.Op == bytecode.OpAppendK || in.Op == bytecode.OpSeal || !bytecode.MayRead(f.Code, pc, int(r)) {
			continue
		}
		reads++
		if pc > 0 && f.Code[pc-1].Op == bytecode.OpSeal && f.Code[pc-1].A == r {
			sealedReads++
		} else {
			t.Errorf("read of r%d at %d (%s) without an OpSeal before it", r, pc, in.Op)
		}
	}
	// h(r) and return r.
	if reads != 2 || sealedReads != 2 {
		t.Errorf("reads and sealed reads of r%d: got %d, %d, want 2, 2", r, reads, sealedReads)
	}
}

func TestCompoundBigIntAccumulation(t *testing.T) {
	const src = `
		function local(n, x) {
			var total = 0n;
			for (var i = 0; i < n; i++) {
				total += x * x;
				if (total < 0n) break;
			}
			return total;
		}
		function captured(n, x) {
			var total = 0n;
			function read() { return total; }
			for (var i = 0; i < n; i++) total += x * x;
			return read;
		}
	`
	prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(s, "local")
	var accumulations, seals int
	for pc, in := range f.Code {
		if in.Accumulate() {
			accumulations++
			if pc == 0 || f.Code[pc-1].Op != bytecode.OpMulAdd {
				t.Errorf("accumulating add at %d has no annotated multiply", pc)
			}
		}
		if in.Op == bytecode.OpSeal {
			seals++
			if pc+1 == len(f.Code) || f.Code[pc+1].Op != bytecode.OpReturn || f.Code[pc+1].A != in.A {
				t.Errorf("seal at %d does not protect the return", pc)
			}
		}
	}
	if accumulations != 1 || seals != 1 {
		t.Errorf("got %d accumulating adds and %d seals, want one of each", accumulations, seals)
	}
	for pc, in := range findFunc(s, "captured").Code {
		if in.Accumulate() {
			t.Errorf("add at %d can mutate a captured variable", pc)
		}
	}
}

// TestAppendLengthReads tests that a read of the length of a variable with appends needs no seal
// of its register.
func TestAppendLengthReads(t *testing.T) {
	const src = `function f(n) { var r = "", m = 0; for (var i = 0; i < n; i++) { r += "x"; m += r.length; } return m; }`
	prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(s, "f")
	if got := countOps(f, bytecode.OpAppendK); got != 1 {
		t.Errorf("OpAppendK instructions: got %d, want 1", got)
	}
	if got := countAppendSeals(f); got != 0 {
		t.Errorf("string seals: got %d, want 0", got)
	}
}

func TestPrependRefusesUnsealedRead(t *testing.T) {
	f := compileF(t, `function f(n) {
		var r = "", saved;
		for (var i = 0; i < n; ) {
			r = "a" + r;
			r = (i ? "b" : "c") + r;
			saved = r[i++];
		}
		return saved;
	}`)
	var constants, additions int
	for _, in := range f.Code {
		switch in.Op {
		case bytecode.OpPrependK:
			constants++
			if in.C != 1 {
				t.Error("constant prepend may grow the string in place")
			}
		case bytecode.OpPrepend:
			t.Error("register prepend may grow the string in place")
		case bytecode.OpAdd:
			if in.C == in.A && in.B != in.A {
				additions++
			}
		}
	}
	if constants != 1 || additions != 1 {
		t.Errorf("got %d constant prepends and %d register additions, want one of each", constants, additions)
	}
}

// TestAppendLoopSeals tests that a loop without appends to a variable with appends seals the
// variable once before it instead of at each read in it.
func TestAppendLoopSeals(t *testing.T) {
	testCases := []struct {
		name string

		// src declares a function f.
		src string

		// appends is the number of OpAppend and OpAppendK instructions of f that extend strings
		// in place, and seals the number of its OpSeal instructions.
		appends int
		seals   int
	}{
		{
			name:    "reads in a later loop",
			src:     `function f(n) { var r = "", m = 0; for (var i = 0; i < n; i++) r = "x" + r; for (var i = 0; i < n; i++) m += r.charCodeAt(i) + r.charCodeAt(0); return m; }`,
			appends: 1,
			seals:   1,
		},
		{
			name:    "reads in a loop with appends",
			src:     `function f(n) { var r = "<"; for (var i = 0; i < n; i++) r += "<"; for (var i = 0; i < n; i++) { g = r; r += "x"; } }`,
			appends: 2,
			seals:   1,
		},
		{
			name:    "reads in a loop with prepends",
			src:     `function f(n) { var r = "<"; for (var i = 0; i < n; i++) r = "<" + r; for (var i = 0; i < n; i++) { r = "x" + r; g = r; } }`,
			appends: 2,
			seals:   1,
		},
		{
			name:    "prepend before another assignment in a loop",
			src:     `function f(n, a, b) { var r = "<", kept = []; for (var i = 0; i < n; i++) r = "x" + r; for (r = "y" + r; kept.length < 3; r = a + b) kept.push(r); return kept; }`,
			appends: 2,
			seals:   1,
		},
		{
			name:    "reads after a sealed loop",
			src:     `function f(n) { var r = "<"; for (var i = 0; i < n; i++) r += "<"; for (var i = 0; i < n; i++) h(r); r += "x"; g = r; }`,
			appends: 2,
			seals:   2,
		},
	}
	for _, tc := range testCases {
		prog, err := parser.ParseScript(wtf8.String(tc.src), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		s, err := compiler.CompileScript(nil, prog, "test.js")
		if err != nil {
			t.Fatal(err)
		}
		f := findFunc(s, "f")
		var appends int
		for _, in := range f.Code {
			if grows(in) {
				appends++
			}
		}
		if seals := countAppendSeals(f); appends != tc.appends || seals != tc.seals {
			var b strings.Builder
			f.Disassemble(&b)
			t.Errorf("%s: appends and seals: got %d, %d, want %d, %d\n%s", tc.name, appends, seals, tc.appends, tc.seals, b.String())
		}
	}
}

// TestAppendLoopScanLimit tests that a function whose loops are too large to scan for appends
// keeps its prepends in place and stays bounded in OpSeal count after the scan limit is reached.
func TestAppendLoopScanLimit(t *testing.T) {
	// Each loop has about 4 nodes per read and a few more.
	const reads = 100
	loops := compiler.MaxLoopScanNodes/(4*reads) + 10
	testCases := []struct {
		name string

		// end ends the body of each loop.
		end string

		// appends is the number of OpPrependK instructions that extend strings in place, and
		// minSeals one less than the smallest number of OpSeal instructions.
		appends  int
		minSeals int
	}{
		{
			name:     "reads",
			appends:  1,
			minSeals: 0,
		},
		{
			name:     "reads and a prepend",
			end:      ` r = "y" + r;`,
			appends:  loops + 1,
			minSeals: loops - 1,
		},
	}
	for _, tc := range testCases {
		var b strings.Builder
		b.WriteString(`function f(n) { var r = ""; for (var i = 0; i < n; i++) r = "x" + r;`)
		for range loops {
			b.WriteString(` for (var i = 0; i < n; i++) {`)
			for range reads {
				b.WriteString(` h(r);`)
			}
			b.WriteString(tc.end + ` }`)
		}
		b.WriteString(` }`)
		prog, err := parser.ParseScript(wtf8.String(b.String()), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		s, err := compiler.CompileScript(nil, prog, "test.js")
		if err != nil {
			t.Fatal(err)
		}
		f := findFunc(s, "f")
		var appends int
		for _, in := range f.Code {
			if in.Op == bytecode.OpPrependK && grows(in) {
				appends++
			}
		}
		if appends != tc.appends {
			t.Errorf("%s: OpPrependK instructions that extend strings in place: got %d, want %d", tc.name, appends, tc.appends)
		}
		if got := countOps(f, bytecode.OpSeal); got <= tc.minSeals {
			t.Errorf("%s: OpSeal instructions: got %d, want more than %d", tc.name, got, tc.minSeals)
		}
	}
}

// grows reports whether in is an append or a prepend that may extend a string in place.
func grows(in bytecode.Instr) bool {
	switch in.Op {
	case bytecode.OpAppend, bytecode.OpAppendK, bytecode.OpPrepend:
		return true
	case bytecode.OpPrependK:
		return in.C == 0
	}
	return false
}

func countAppendSeals(f *bytecode.Func) int {
	regs := map[int32]bool{}
	for _, in := range f.Code {
		if grows(in) {
			regs[in.A] = true
		}
	}
	var count int
	for _, in := range f.Code {
		if in.Op == bytecode.OpSeal && regs[in.A] {
			count++
		}
	}
	return count
}

func TestAppendDisjointBlockScopes(t *testing.T) {
	const blocks = 70
	var src strings.Builder
	src.WriteString("function f(n) { for (var i = 0; i < n; i++) {\n")
	for range blocks {
		src.WriteString(`{ let s = ""; s += "a"; s += "b"; g = s; }` + "\n")
	}
	src.WriteString("} }\n")
	f := compileF(t, src.String())
	if got := countOps(f, bytecode.OpAppendK); got != 2*blocks {
		t.Errorf("OpAppendK instructions: got %d, want %d", got, 2*blocks)
	}
	if got := countOps(f, bytecode.OpConcatK); got != 0 {
		t.Errorf("OpConcatK instructions: got %d, want 0", got)
	}
}

func TestAppendNestedMentionsCache(t *testing.T) {
	testCases := []struct {
		name    string
		src     string
		appends int
		concats int
	}{
		{
			name: "function and class mentions",
			src: `function f(n) {
				var a = "", b = "", c = "";
				for (var i = 0; i < n; i++) {
					a += "x"; a += "y";
					b += "x"; b += "y";
					c += "x"; c += "y";
				}
				class C { m() { return b; } }
				return [() => a, C, c];
			}`,
			appends: 2,
			concats: 4,
		},
		{
			name: "empty nested arrow",
			src: `function f(n) {
				var a = "", b = "";
				for (var i = 0; i < n; i++) {
					a += "x";
					b += "y";
				}
				return [() => {}, a, b];
			}`,
			appends: 2,
			concats: 0,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			if got := countOps(f, bytecode.OpAppend) + countOps(f, bytecode.OpAppendK); got != tc.appends {
				t.Errorf("OpAppend/OpAppendK: got %d, want %d", got, tc.appends)
			}
			if got := countOps(f, bytecode.OpConcatK); got != tc.concats {
				t.Errorf("OpConcatK: got %d, want %d", got, tc.concats)
			}
		})
	}
}

func TestAppendBindingOperand(t *testing.T) {
	testCases := []struct {
		name string
		src  string
	}{
		{
			name: "indexed store of compound append",
			src:  `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = (s += "a"); } return out; }`,
		},
		{
			name: "indexed store of addition append",
			src:  `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = (s = s + "a"); } return out; }`,
		},
		{
			name: "array literal element",
			src:  `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = [s += "a"]; } return out; }`,
		},
		{
			name: "return in loop",
			src:  `function f(n) { let s = ""; for (let i = 0; i < n; i++) { if (i === n - 1) return (s += "a"); s += "a"; } return s; }`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			appends := countOps(f, bytecode.OpAppendK)
			if appends == 0 {
				var b strings.Builder
				f.Disassemble(&b)
				t.Fatalf("expected OpAppendK, got none:\n%s", b.String())
			}
			if got := countAppendSeals(f); got == 0 {
				var b strings.Builder
				f.Disassemble(&b)
				t.Errorf("expected OpSeal on the appended register, got none:\n%s", b.String())
			}
			if got := countOps(f, bytecode.OpConcatK); got != 0 {
				var b strings.Builder
				f.Disassemble(&b)
				t.Errorf("OpConcatK instructions: got %d, want 0\n%s", got, b.String())
			}
		})
	}

	// Verify runtime correctness: elements stored in out keep their snapshot values
	// even after subsequent iterations continue appending to s.
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	const script = `
		function build(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "a";
				out[i] = (s += "a");
			}
			return out;
		}
		function buildAdd(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s = s + "b";
				out[i] = (s = s + "b");
			}
			return out;
		}
		function check(arr, ch) {
			for (let i = 0; i < arr.length; i++) {
				if (arr[i] !== ch.repeat(2 * (i + 1))) {
					return "mismatch at " + i + ": got " + arr[i];
				}
			}
			return "ok";
		}
		check(build(200), "a") + ":" + check(buildAdd(200), "b");
	`
	s, err := cx.ParseScript(nil, "append_binding_operand.js", wtf8.String(script))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cx.ToString(v)); got != "ok:ok" {
		t.Errorf("runtime check = %q, want %q", got, "ok:ok")
	}
}

func TestAppendTrickyExpressionContexts(t *testing.T) {
	testCases := []struct {
		name    string
		src     string
		appends int
	}{
		{
			name:    "array literal",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = [s += "a", s += "b"]; } return out; }`,
			appends: 3,
		},
		{
			name:    "object literal",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = { x: (s += "a"), y: (s += "b") }; } return out; }`,
			appends: 3,
		},
		{
			name:    "call arguments",
			src:     `function f(n, sink) { let s = ""; for (let i = 0; i < n; i++) { s += "x"; sink(s += "a", s += "b"); } return s; }`,
			appends: 3,
		},
		{
			name:    "ternary branches",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = (i % 2 === 0 ? (s += "a") : (s += "b")); } return out; }`,
			appends: 3,
		},
		{
			name:    "sequence expression",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; out[i] = (0, s += "a"); } return out; }`,
			appends: 2,
		},
		{
			name:    "destructuring array default",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; let [v = (s += "a")] = []; out[i] = v; } return out; }`,
			appends: 2,
		},
		{
			name:    "destructuring object default",
			src:     `function f(n) { let s = "", out = []; for (let i = 0; i < n; i++) { s += "x"; let { p = (s += "a") } = {}; out[i] = p; } return out; }`,
			appends: 2,
		},
		{
			name:    "string append and bigint accum in same function",
			src:     `function f(n, x) { let s = "", total = 0n, out = []; for (let i = 0; i < n; i++) { s += "x"; total += x * x; out[i] = [s += "a", total]; } return [s, total, out]; }`,
			appends: 2,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			if got := countOps(f, bytecode.OpAppendK); got != tc.appends {
				var b strings.Builder
				f.Disassemble(&b)
				t.Errorf("OpAppendK instructions: got %d, want %d\n%s", got, tc.appends, b.String())
			}
			if got := countOps(f, bytecode.OpConcatK); got != 0 {
				var b strings.Builder
				f.Disassemble(&b)
				t.Errorf("OpConcatK instructions: got %d, want 0\n%s", got, b.String())
			}
			if got := countAppendSeals(f); got == 0 {
				var b strings.Builder
				f.Disassemble(&b)
				t.Errorf("expected at least one OpSeal on the appended register\n%s", b.String())
			}
		})
	}

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	const script = `
		function checkSnapshots(arr, expectFn) {
			for (let i = 0; i < arr.length; i++) {
				const want = expectFn(i);
				if (arr[i] !== want) {
					return "mismatch at " + i + ": got " + arr[i] + ", want " + want;
				}
			}
			return "ok";
		}

		function testArray(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				const pair = [s += "a", s += "b"];
				out.push(pair[0] + "|" + pair[1]);
			}
			return checkSnapshots(out, i => "xab".repeat(i) + "xa|" + "xab".repeat(i + 1));
		}

		function testObject(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				const obj = { x: (s += "a"), y: (s += "b") };
				out.push(obj.x + "|" + obj.y);
			}
			return checkSnapshots(out, i => "xab".repeat(i) + "xa|" + "xab".repeat(i + 1));
		}

		function testCall(n) {
			let s = "", out = [];
			function sink(a, b) { out.push(a + "|" + b); }
			for (let i = 0; i < n; i++) {
				s += "x";
				sink(s += "a", s += "b");
			}
			return checkSnapshots(out, i => "xab".repeat(i) + "xa|" + "xab".repeat(i + 1));
		}

		function testTernary(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				out[i] = (i % 2 === 0 ? (s += "a") : (s += "b"));
			}
			let cur = "";
			return checkSnapshots(out, i => {
				cur += "x" + (i % 2 === 0 ? "a" : "b");
				return cur;
			});
		}

		function testSequence(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				out[i] = (0, s += "a");
			}
			return checkSnapshots(out, i => "xa".repeat(i + 1));
		}

		function testDestructArray(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				let [v = (s += "a")] = [];
				out[i] = v;
			}
			return checkSnapshots(out, i => "xa".repeat(i + 1));
		}

		function testDestructObject(n) {
			let s = "", out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				let { p = (s += "a") } = {};
				out[i] = p;
			}
			return checkSnapshots(out, i => "xa".repeat(i + 1));
		}

		function testMixedBigInt(n, x) {
			let s = "", total = 0n, out = [];
			for (let i = 0; i < n; i++) {
				s += "x";
				total += x * x;
				out[i] = [s += "a", total];
			}
			for (let i = 0; i < n; i++) {
				if (out[i][0] !== "xa".repeat(i + 1)) return "str mismatch " + i;
				if (out[i][1] !== BigInt(i + 1) * x * x) return "bigint mismatch " + i;
			}
			return "ok";
		}

		[
			testArray(120),
			testObject(120),
			testCall(120),
			testTernary(120),
			testSequence(120),
			testDestructArray(120),
			testDestructObject(120),
			testMixedBigInt(120, 100000000000000000000n),
		].join(",");
	`
	s, err := cx.ParseScript(nil, "append_tricky_contexts.js", wtf8.String(script))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	const want = "ok,ok,ok,ok,ok,ok,ok,ok"
	if got := string(cx.ToString(v)); got != want {
		t.Errorf("runtime check = %q, want %q", got, want)
	}
}

func TestAppendNestedLoopHoistedSeal(t *testing.T) {
	const src = `function f(n, m) {
		let s = "", out = [];
		for (let i = 0; i < n; i++) {
			s += "a";
			s += "b";
			for (let j = 0; j < m; j++) {
				out.push(s);
			}
		}
		return out;
	}`
	f := compileF(t, src)
	if got := countOps(f, bytecode.OpAppendK); got != 2 {
		var b strings.Builder
		f.Disassemble(&b)
		t.Fatalf("OpAppendK instructions: got %d, want 2\n%s", got, b.String())
	}
	if got := countOps(f, bytecode.OpConcatK); got != 0 {
		var b strings.Builder
		f.Disassemble(&b)
		t.Fatalf("OpConcatK instructions: got %d, want 0\n%s", got, b.String())
	}
	if got := countAppendSeals(f); got != 1 {
		var b strings.Builder
		f.Disassemble(&b)
		t.Fatalf("OpSeal instructions on appended reg: got %d, want 1\n%s", got, b.String())
	}

	// Find the single OpSeal and verify it is outside (before) the inner loop's back-edge range.
	var appendReg int32 = -1
	var sealPC = -1
	type backEdge struct{ target, pc int }
	var loops []backEdge
	for pc, in := range f.Code {
		if in.Op == bytecode.OpAppendK {
			appendReg = in.A
		}
		if in.Op == bytecode.OpSeal && in.A == appendReg {
			sealPC = pc
		}
		if in.Op == bytecode.OpLoopLt || in.Op == bytecode.OpLoopLe || in.Op == bytecode.OpLoopIf || in.Op == bytecode.OpJump {
			if int(in.A) < pc {
				loops = append(loops, backEdge{target: int(in.A), pc: pc})
			}
		}
	}
	if len(loops) < 2 {
		var b strings.Builder
		f.Disassemble(&b)
		t.Fatalf("expected at least 2 loop back-edges, got %d\n%s", len(loops), b.String())
	}
	// The first back-edge in bytecode order belongs to the inner loop.
	inner := loops[0]
	if sealPC < 0 || (sealPC >= inner.target && sealPC <= inner.pc) {
		var b strings.Builder
		f.Disassemble(&b)
		t.Errorf("OpSeal at pc %d should be hoisted outside inner loop [%d, %d]\n%s", sealPC, inner.target, inner.pc, b.String())
	}

	// Verify runtime snapshots from the inner loop survive later outer-loop appends.
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	const run = src + `
		const res = f(60, 3);
		let status = "ok";
		if (res.length !== 180) {
			status = "length " + res.length;
		} else {
			for (let i = 0; i < 60; i++) {
				const want = "ab".repeat(i + 1);
				for (let j = 0; j < 3; j++) {
					if (res[i * 3 + j] !== want) {
						status = "mismatch at " + i + "," + j + ": " + res[i * 3 + j];
						break;
					}
				}
			}
		}
		status;
	`
	s, err := cx.ParseScript(nil, "nested_loop_hoisted_seal.js", wtf8.String(run))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cx.ToString(v)); got != "ok" {
		t.Errorf("runtime check = %q, want %q", got, "ok")
	}
}

// TestAppendLoopScanLimitMultiCandidate tests that a multi-candidate loop scan exceeding
// MaxLoopScanNodes skips hoisting OpSeal ahead of the loop (leaving settleAppends to seal each
// read branch inside the loop) while preserving in-place appends and runtime snapshot values.
// Only the post-walk budget check in sealLoop is observable in bytecode; the pre-walk and
// in-walk checks only avoid extra walking when the post-walk check is active.
func TestAppendLoopScanLimitMultiCandidate(t *testing.T) {
	// Each "k += 1;" is 4 AST nodes (ExprStmt, AssignExpr, Identifier, NumberLit).
	stmts := compiler.MaxLoopScanNodes/4 + 100
	var b strings.Builder
	b.WriteString(`function f(n) {
		let a = "", b = "", out = [], k = 0;
		for (let i = 0; i < n; i++) { a += "a"; b += "b"; }
		for (let i = 0; i < 2; i++) {
			if (i === 0) {
				out.push(a, b);
			} else {
				out.push(a, b);
			}
			if (false) {
`)
	for range stmts {
		b.WriteString("k += 1;")
	}
	b.WriteString(`
			}
		}
		for (let i = 0; i < n; i++) { a += "x"; b += "y"; }
		return out.join(",") + "|" + a + "|" + b;
	}
	f(5);
`)
	src := wtf8.String(b.String())

	prog, err := parser.ParseScript(src, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.CompileScript(nil, prog, "multi_candidate_scan_limit.js")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(compiled, "f")
	var appends int
	for _, in := range f.Code {
		if in.Op == bytecode.OpAppendK && grows(in) {
			appends++
		}
	}
	if appends != 4 {
		t.Errorf("OpAppendK instructions that extend strings in place: got %d, want %d", appends, 4)
	}
	// Without loop-hoisted seals, settleAppends emits one OpSeal per accumulator in each branch
	// of the if/else (4 inside the loop) plus 2 for the final return expression (6 total).
	// With loop-hoisted seals, sealLoop emits only 2 ahead of the loop (4 total).
	if got := countOps(f, bytecode.OpSeal); got != 6 {
		t.Errorf("OpSeal instructions: got %d, want 6", got)
	}

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "multi_candidate_scan_limit.js", src)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	const want = "aaaaa,bbbbb,aaaaa,bbbbb|aaaaaxxxxx|bbbbbyyyyy"
	if got := string(cx.ToString(v)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExclusiveReadsPreservedAcrossFusedSkip(t *testing.T) {
	tests := []struct {
		name string
		code []bytecode.Instr
	}{
		{
			name: "OpMulAdd temp reuses exclusive register",
			code: []bytecode.Instr{
				{Op: bytecode.OpAppendK, A: 3, B: 0, C: 0},
				{Op: bytecode.OpMulAdd, A: 3, B: 0, C: 1},
				{Op: bytecode.OpAdd, A: 2, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
		},
		{
			name: "OpMulSub temp reuses exclusive register",
			code: []bytecode.Instr{
				{Op: bytecode.OpAppendK, A: 3, B: 0, C: 0},
				{Op: bytecode.OpMulSub, A: 3, B: 0, C: 1},
				{Op: bytecode.OpSub, A: 2, B: 0, C: 3},
				{Op: bytecode.OpReturn, A: 3},
			},
		},
		{
			name: "FlagDiscard OpGetIndex reuses exclusive register",
			code: []bytecode.Instr{
				{Op: bytecode.OpAppendK, A: 3, B: 0, C: 0},
				{Op: bytecode.OpGetIndex, A: 3, B: 0, C: 1, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 2, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
		},
		{
			name: "OpBitAndK + OpShlK(FlagDiscard) + OpAdd reuses exclusive register",
			code: []bytecode.Instr{
				{Op: bytecode.OpAppendK, A: 3, B: 0, C: 0},
				{Op: bytecode.OpBitAndK, A: 3, B: 0, C: 0xff},
				{Op: bytecode.OpShlK, A: 3, B: 3, C: 8, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 0, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			refused, seals := compiler.ExclusiveReadsForTest(tc.code, []int32{3}, false)
			var sealed bool
			for _, m := range seals {
				if m&1 != 0 {
					sealed = true
					break
				}
			}
			if refused&1 == 0 && !sealed {
				t.Errorf("exclusiveReads dropped exclusive tracking for r3 (refused=%#x, seals=%v)", refused, seals)
			}
		})
	}
}
