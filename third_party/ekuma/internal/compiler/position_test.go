// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"errors"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestPosition(t *testing.T) {
	testCases := []struct {
		name string
		src  string
		op   bytecode.Opcode

		// last selects the last instruction with op instead of the first.
		last bool

		line   int
		column int
	}{
		{
			name:   "method call",
			src:    "a.\n  b()",
			op:     bytecode.OpCall,
			line:   2,
			column: 3,
		},
		{
			name:   "call after a call in its arguments",
			src:    "f(\n  g())",
			op:     bytecode.OpCallUndef,
			last:   true,
			line:   1,
			column: 1,
		},
		{
			name:   "call of a call",
			src:    "f()()",
			op:     bytecode.OpCallUndef,
			last:   true,
			line:   1,
			column: 4,
		},
		{
			name:   "property read",
			src:    "var v = 1;\nv + a.\n  b",
			op:     bytecode.OpGetProp,
			line:   3,
			column: 3,
		},
		{
			name:   "global reference",
			src:    "var v = 1;\nv + é + a",
			op:     bytecode.OpGetGlobal,
			last:   true,
			line:   2,
			column: 9,
		},
		{
			name:   "upvalue update TDZ",
			src:    "{\n  const f = () => {\n    g(),\n      x++;\n  };\n  let x = 1;\n}",
			op:     bytecode.OpIncUpval,
			line:   4,
			column: 7,
		},
		{
			name:   "compound assignment read TDZ",
			src:    "{\n  g(),\n    x += 1;\n  let x = 1;\n}",
			op:     bytecode.OpCheckTDZ,
			line:   3,
			column: 5,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(tc.src), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			f, err := compiler.CompileScript(nil, prog, "test.js")
			if err != nil {
				t.Fatal(err)
			}
			var find func(*bytecode.Func) (*bytecode.Func, int)
			find = func(fn *bytecode.Func) (*bytecode.Func, int) {
				pc := -1
				for i, in := range fn.Code {
					if in.Op != tc.op {
						continue
					}
					pc = i
					if !tc.last {
						return fn, pc
					}
				}
				if pc >= 0 {
					return fn, pc
				}
				for _, child := range fn.Protos {
					if cf, cpc := find(child); cpc >= 0 {
						return cf, cpc
					}
				}
				return nil, -1
			}
			fn, pc := find(f)
			if pc < 0 {
				t.Fatalf("no instruction with opcode %d", tc.op)
			}
			if line, column := fn.Position(nil, pc); line != tc.line || column != tc.column {
				t.Errorf("Position: got %d:%d, want %d:%d", line, column, tc.line, tc.column)
			}
		})
	}
}

func TestClassInstanceFieldsReuseRegisters(t *testing.T) {
	compile := func(n int) int {
		t.Helper()
		src := "class C {\n"
		for i := range n {
			src += "  f" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + " = 1;\n"
		}
		src += "}\n"
		prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		f, err := compiler.CompileScript(nil, prog, "class.js")
		if err != nil {
			t.Fatal(err)
		}
		return f.NumRegs
	}
	small := compile(4)
	large := compile(40)
	if large != small {
		t.Errorf("NumRegs grew with non-static fields: 4 fields -> %d, 40 fields -> %d", small, large)
	}
}

func TestErrorColumn(t *testing.T) {
	// Direct eval redeclaring an enclosing lexical variable is a compiler error.
	// 'é' is 2 UTF-8 bytes and '😀' is 4 UTF-8 bytes (2 UTF-16 code units); each counts as 1 column.
	src := `const s = "é😀"; var x = 2`
	prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	scope := &bytecode.EvalScope{
		Vars: []bytecode.EvalVar{
			{Name: "x", BlocksVar: true},
		},
	}
	_, err = compiler.CompileEval(nil, prog, len(prog.Source), "<eval>", scope)
	ce, ok := errors.AsType[*compiler.Error](err)
	if !ok {
		t.Fatalf("got %v, want *compiler.Error", err)
	}
	if ce.Line != 1 || ce.Column != 21 {
		t.Errorf("got %d:%d, want 1:21", ce.Line, ce.Column)
	}
}
