// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// TestLiteralStores tests that a literal stored to a local variable is moved once, and that
// an object literal defines a field from the register of a local variable.
func TestLiteralStores(t *testing.T) {
	testCases := []struct {
		name  string
		src   string
		moves int
	}{
		{
			name:  "object",
			src:   `function f(x, y) { const o = {x, y: y}; return o.x; }`,
			moves: 2,
		},
		{
			name:  "array",
			src:   `function f(x) { let a = [x]; a = [a]; return a.length; }`,
			moves: 2,
		},
		{
			// The substitution reads the local directly into OpToString.
			name:  "template",
			src:   "function f(x) { let s = `${x}!`; return s.length; }",
			moves: 0,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(tc.src), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			s, err := compiler.CompileScript(nil, prog, "test.js")
			if err != nil {
				t.Fatal(err)
			}
			f := findFunc(s, "f")
			if f == nil {
				t.Fatal("function f not found")
			}
			var moves int
			for _, i := range f.Code {
				if i.Op == bytecode.OpMove {
					moves++
				}
			}
			if moves != tc.moves {
				t.Errorf("moves: got %d, want %d", moves, tc.moves)
			}
		})
	}
}

// TestConstantArrayLiteral tests that an array literal of constants is one instruction that
// writes the array to its destination, a new register or a local variable.
func TestConstantArrayLiteral(t *testing.T) {
	const lit = `[1, -2.5, "s", 3n, true, false, null, undefined, void 0]`
	want := []bytecode.Const{
		{
			Kind: bytecode.ConstNumber,
			Num:  1,
		},
		{
			Kind: bytecode.ConstNumber,
			Num:  -2.5,
		},
		{
			Kind: bytecode.ConstString,
			Str:  "s",
		},
		bytecode.BigIntConst(big.NewInt(3)),
		{
			Kind: bytecode.ConstTrue,
		},
		{
			Kind: bytecode.ConstFalse,
		},
		{
			Kind: bytecode.ConstNull,
		},
		{
			Kind: bytecode.ConstUndefined,
		},
		{
			Kind: bytecode.ConstUndefined,
		},
	}
	testCases := []struct {
		name string
		src  string
	}{
		{
			name: "new register",
			src:  `function f() { return ` + lit + `; }`,
		},
		{
			name: "local variable",
			src:  `function f() { let a; a = ` + lit + `; return a; }`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(tc.src), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			s, err := compiler.CompileScript(nil, prog, "test.js")
			if err != nil {
				t.Fatal(err)
			}
			f := findFunc(s, "f")
			if f == nil {
				t.Fatal("function f not found")
			}
			var arrays []bytecode.Instr
			for _, i := range f.Code {
				switch i.Op {
				case bytecode.OpNewArrayK:
					arrays = append(arrays, i)
				case bytecode.OpNewArray, bytecode.OpArrayPush, bytecode.OpMove:
					t.Errorf("%v in the code", i.Op)
				}
			}
			if len(arrays) != 1 {
				t.Fatalf("OpNewArrayK: got %d, want 1", len(arrays))
			}
			if a := arrays[0]; !reflect.DeepEqual(f.Consts[a.B:a.B+a.C], want) {
				t.Errorf("elements: got %+v, want %+v", f.Consts[a.B:a.B+a.C], want)
			}
		})
	}
}

// TestMixedArrayLiteral tests that an array literal with an element other than a constant pushes
// its elements, and keeps no constants for its leading constant elements.
func TestMixedArrayLiteral(t *testing.T) {
	prog, err := parser.ParseScript(`function f(x) { return [1, 2, x]; }`, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := compiler.CompileScript(nil, prog, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(s, "f")
	if f == nil {
		t.Fatal("function f not found")
	}
	var pushes int
	for _, i := range f.Code {
		switch i.Op {
		case bytecode.OpArrayPush:
			pushes++
		case bytecode.OpNewArrayK:
			t.Errorf("%v in the code", i.Op)
		}
	}
	if pushes != 3 {
		t.Errorf("OpArrayPush: got %d, want 3", pushes)
	}
	if len(f.Consts) != 0 {
		t.Errorf("constants: got %+v, want none", f.Consts)
	}
}

func TestConstantPoolZeroDedup(t *testing.T) {
	for _, extra := range []int{0, 24} {
		t.Run(fmt.Sprintf("extra=%d", extra), func(t *testing.T) {
			var src strings.Builder
			src.WriteString("function f(x) { var s = 0;\n")
			for i := 1; i <= extra; i++ {
				fmt.Fprintf(&src, "s += %d.5;\n", i)
			}
			for range 10 {
				src.WriteString("if (x < 0) s += -0;\nif (x > 0) s += 0;\n")
			}
			src.WriteString("return s; }\n")
			f := compileF(t, src.String())
			var posZeros, negZeros int
			posBits := math.Float64bits(0)
			negBits := math.Float64bits(math.Copysign(0, -1))
			for _, c := range f.Consts {
				if c.Kind != bytecode.ConstNumber {
					continue
				}
				switch math.Float64bits(c.Num) {
				case posBits:
					posZeros++
				case negBits:
					negZeros++
				}
			}
			if posZeros != 1 || negZeros != 1 {
				t.Errorf("zero constants (+0, -0): got (%d, %d), want (1, 1)", posZeros, negZeros)
			}
		})
	}
}

func TestLongStringChainBoundsRegs(t *testing.T) {
	var src strings.Builder
	src.WriteString(`function f(x) { return "a"`)
	for i := range 500 {
		if i%2 == 0 {
			src.WriteString(` + x`)
		} else {
			src.WriteString(` + "b"`)
		}
	}
	src.WriteString(`; }`)
	f := compileF(t, src.String())
	if f.NumRegs > 80 {
		t.Errorf("NumRegs = %d, want <= 80 for a 500-part string chain", f.NumRegs)
	}
}

func TestLongTemplateBoundsRegs(t *testing.T) {
	for _, tc := range []struct {
		name string
		part string
	}{
		{name: "exprs", part: `${x}b`},
		{name: "literals", part: `${"a"}${1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var src strings.Builder
			src.WriteString("function f(x) { return `a")
			for range 500 {
				src.WriteString(tc.part)
			}
			src.WriteString("`; }")
			f := compileF(t, src.String())
			if f.NumRegs > 80 {
				t.Errorf("NumRegs = %d, want <= 80 for a 500-part template", f.NumRegs)
			}
		})
	}
}

func TestConcatInertPreservesMultiPart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		concats int
		checks  int
	}{
		{
			name:    "stringChain with inert tail",
			src:     `function f(x, y) { return "a" + x + "b" + 1 + true + null + 2n + undefined + !y + (void y) + (typeof y); }`,
			concats: 1,
			checks:  0,
		},
		{
			name:    "template with inert tail",
			src:     "function f(x, y) { return `a${x}b${1}${true}${null}${2n}${undefined}${!y}${void y}${typeof y}c`; }",
			concats: 1,
			checks:  0,
		},
		{
			name:    "stringChain with local operands defers check to OpToAddString",
			src:     `function f(a, b, c) { return "" + a + b + c; }`,
			concats: 1,
			checks:  0,
		},
		{
			name:    "template with local operands defers check to OpToString",
			src:     "function f(a, b, c) { return `${\"\"}${a}${b}${c}`; }",
			concats: 1,
			checks:  0,
		},
		{
			name:    "stringChain checks length before non-local non-inert operand",
			src:     `function f(a, b, g) { return "" + a + b + g(); }`,
			concats: 1,
			checks:  1,
		},
		{
			name:    "template checks length before non-local non-inert operand",
			src:     "function f(a, b, g) { return `${\"\"}${a}${b}${g()}`; }",
			concats: 1,
			checks:  1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			var gotConcats, gotChecks int
			for _, in := range f.Code {
				switch in.Op {
				case bytecode.OpConcat:
					gotConcats++
				case bytecode.OpCheckConcat:
					gotChecks++
				}
			}
			if gotConcats != tc.concats {
				t.Errorf("OpConcat count = %d, want %d", gotConcats, tc.concats)
			}
			if gotChecks != tc.checks {
				t.Errorf("OpCheckConcat count = %d, want %d", gotChecks, tc.checks)
			}
		})
	}
}
