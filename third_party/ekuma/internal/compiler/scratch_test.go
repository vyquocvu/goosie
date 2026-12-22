// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// function returns a script that calls a function declaring n variables, whose body ends with body.
func function(n int, body string) string {
	var b strings.Builder
	b.WriteString("(function () {\n")
	for i := range n {
		fmt.Fprintf(&b, "var v%d;\n", i)
	}
	b.WriteString(body)
	b.WriteString("})();\n")
	return b.String()
}

func TestScratchLimits(t *testing.T) {
	testCases := []struct {
		name string
		srcs []string

		// wantFns is the number of function states kept, with the script's own.
		wantFns int
	}{
		{
			name: "shorter closure run list",
			srcs: []string{
				`function f(x) { const a = () => x, b = () => x; x = 1; return [a, b]; }
				 function g(y) { const c = () => y; y = 2; return c; }`,
				"42",
			},
			wantFns: 3,
		},
		{
			name: "large function",
			srcs: []string{
				function(compiler.MaxFreeMapLen+1, strings.Repeat("x = 1;\n", compiler.MaxFreeCode)),
			},
			wantFns: 1,
		},
		{
			name: "deep nesting",
			srcs: []string{
				strings.Repeat("(function () {\n", 2*compiler.MaxFreeFns) + strings.Repeat("})();\n", 2*compiler.MaxFreeFns),
			},
			wantFns: compiler.MaxFreeFns,
		},
		{
			name: "small function after a large one",
			srcs: []string{
				function(compiler.MaxSparseMapLen+1, ""),
				function(1, ""),
			},
			wantFns: 1,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var progs []*ast.Program
			for _, src := range tc.srcs {
				prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
				if err != nil {
					t.Fatal(err)
				}
				progs = append(progs, prog)
			}
			code, fns, symChunks, bindChunks, copyFuncs := compiler.KeptScratch(progs...)
			if copyFuncs != 0 {
				t.Errorf("closure functions retained by copy runs: got %d, want 0", copyFuncs)
			}
			if code > compiler.MaxFreeCode {
				t.Errorf("code buffers: got %d elements, want at most %d", code, compiler.MaxFreeCode)
			}
			if symChunks > compiler.MaxFreeChunks {
				t.Errorf("symbol chunks: got %d, want at most %d", symChunks, compiler.MaxFreeChunks)
			}
			if bindChunks > compiler.MaxFreeChunks {
				t.Errorf("binding chunks: got %d, want at most %d", bindChunks, compiler.MaxFreeChunks)
			}
			if fns != tc.wantFns {
				t.Errorf("function states: got %d, want %d", fns, tc.wantFns)
			}
		})
	}
}

func TestModuleScratchReuse(t *testing.T) {
	t.Run("repeated module compiles", func(t *testing.T) {
		prog, err := parser.ParseModule(wtf8.String(`export const a = 1; export let b = a + 2;`), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		codeBufs, code, fns, symChunks, bindChunks, copyFuncs := compiler.KeptModuleScratch(prog, prog, prog, prog)
		if copyFuncs != 0 {
			t.Errorf("closure functions retained by copy runs: got %d, want 0", copyFuncs)
		}
		if codeBufs != 1 {
			t.Errorf("code buffers: got %d, want 1", codeBufs)
		}
		if code > compiler.MaxFreeCode {
			t.Errorf("code buffer elements: got %d, want at most %d", code, compiler.MaxFreeCode)
		}
		if fns != 2 {
			t.Errorf("function states (module + env): got %d, want 2", fns)
		}
		if symChunks > compiler.MaxFreeChunks || bindChunks > compiler.MaxFreeChunks {
			t.Errorf("chunks: got sym=%d bind=%d, want at most %d", symChunks, bindChunks, compiler.MaxFreeChunks)
		}
	})
	t.Run("large module env exceeds map limit", func(t *testing.T) {
		var src strings.Builder
		for i := range compiler.MaxFreeMapLen + 1 {
			fmt.Fprintf(&src, "export let v%d = %d;\n", i, i)
		}
		prog, err := parser.ParseModule(wtf8.String(src.String()), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		codeBufs, _, fns, _, _, _ := compiler.KeptModuleScratch(prog)
		if codeBufs != 1 {
			t.Errorf("code buffers: got %d, want 1", codeBufs)
		}
		if fns != 1 {
			t.Errorf("function states: got %d, want 1 (oversized env dropped)", fns)
		}
	})
}

func TestNumRegsBounded(t *testing.T) {
	compileNumRegs := func(t *testing.T, src string) int {
		t.Helper()
		prog, err := parser.ParseScript(wtf8.String(src), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		f, err := compiler.CompileScript(nil, prog, "watermark.js")
		if err != nil {
			t.Fatal(err)
		}
		return f.Protos[0].NumRegs
	}

	testCases := []struct {
		name  string
		build func(n int) string
	}{
		{
			name: "sequential class instance fields",
			build: func(n int) string {
				var b strings.Builder
				b.WriteString("function f(x) { return class C {\n")
				for i := range n {
					fmt.Fprintf(&b, "  f%d = x + %d;\n", i, i)
				}
				b.WriteString("}; }\n")
				return b.String()
			},
		},
		{
			name: "sequential class instance accessors and methods",
			build: func(n int) string {
				var b strings.Builder
				b.WriteString("function f(x) { return class C {\n")
				for i := range n {
					fmt.Fprintf(&b, "  accessor a%d = x + %d;\n  m%d() { return %d; }\n", i, i, i, i)
				}
				b.WriteString("}; }\n")
				return b.String()
			},
		},
		{
			name: "sequential decorated class elements",
			build: func(n int) string {
				var b strings.Builder
				b.WriteString("function f(dec, x) { return @dec class C {\n")
				for i := range n {
					fmt.Fprintf(&b, "  @dec f%d = x + %d;\n  @dec static s%d = %d;\n  static { x; }\n", i, i, i, i)
				}
				b.WriteString("}; }\n")
				return b.String()
			},
		},
		{
			name: "sequential statements",
			build: func(n int) string {
				var b strings.Builder
				b.WriteString("function f(a, o) {\n  let s = 0;\n")
				for i := range n {
					fmt.Fprintf(&b, "  s += a[%d] + o.p;\n", i)
					fmt.Fprintf(&b, "  if (s > %d) { s -= 1; }\n", i)
					fmt.Fprintf(&b, "  try { s += 1; } catch (e) { s += e; } finally { s += 0; }\n")
					fmt.Fprintf(&b, "  switch (s) { case %d: s += 2; break; }\n", i)
					fmt.Fprintf(&b, "  for (let k in o) { s += k.length; }\n")
					fmt.Fprintf(&b, "  for (let v of a) { s += v; }\n")
				}
				b.WriteString("  return s;\n}\n")
				return b.String()
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			small := compileNumRegs(t, tc.build(5))
			large := compileNumRegs(t, tc.build(50))
			if large != small {
				t.Errorf("NumRegs grew with element count: n=5 got %d, n=50 got %d", small, large)
			}
		})
	}
}

func TestMaxRegsLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("function f() {\n")
	for i := range 65536 {
		fmt.Fprintf(&b, "let v%d;\n", i)
	}
	b.WriteString("}\n")
	prog, err := parser.ParseScript(wtf8.String(b.String()), parser.Options{})
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	_, err = compiler.CompileScript(nil, prog, "test.js")
	if err == nil {
		t.Fatal("CompileScript succeeded, want error for >65535 registers")
	}
	if _, ok := errors.AsType[*compiler.Error](err); !ok {
		t.Errorf("error = %T (%v), want *compiler.Error", err, err)
	}
}
