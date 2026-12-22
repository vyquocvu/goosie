// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func BenchmarkConstantPoolZero(b *testing.B) {
	var src strings.Builder
	src.WriteString("function f(x) {\nvar s = 0;\n")
	for range 200 {
		src.WriteString("if (x < 0) s += -0;\nif (x > 0) s += 0;\n")
	}
	src.WriteString("return s;\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	var consts int
	for b.Loop() {
		fn, err := compiler.CompileScript(nil, prog, "bench.js")
		if err != nil {
			b.Fatal(err)
		}
		consts = len(fn.Protos[0].Consts)
	}
	b.ReportMetric(float64(consts), "consts")
}

func BenchmarkAppendCapturedNested(b *testing.B) {
	var src strings.Builder
	src.WriteString("function f(n) {\nvar r = \"\";\nfunction read() { return r; }\nfor (var i = 0; i < n; i++) {\n")
	for range 200 {
		src.WriteString("r += \"x\";\n")
	}
	src.WriteString("}\nreturn read;\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "bench.js"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileModule(b *testing.B) {
	const src = `
export const a = 1;
export let b = 2;
export function add(x, y) { return x + y + a + b; }
export default add(a, b);
`
	prog, err := parser.ParseModule(wtf8.String(src), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := compiler.CompileModule(nil, prog, "bench.mjs"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileRedeclaresManyDecls(b *testing.B) {
	var src strings.Builder
	src.WriteString("function f(")
	const n = 200
	for i := range n {
		if i > 0 {
			src.WriteString(", ")
		}
		fmt.Fprintf(&src, "p%d", i)
	}
	src.WriteString(") {\n")
	for i := range n {
		fmt.Fprintf(&src, "var v%d = %d;\n", i, i)
	}
	src.WriteString("return () => p0")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&src, " + p%d", i)
	}
	src.WriteString(";\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "bench.js"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileEvalAnnexB(b *testing.B) {
	var src strings.Builder
	const n = 400
	for i := range n {
		fmt.Fprintf(&src, "var v%d = %d;\n", i, i)
	}
	for i := range n {
		fmt.Fprintf(&src, "{ function fn%d() { return %d; } }\n", i, i)
	}
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	es := &bytecode.EvalScope{}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileEval(nil, prog, len(prog.Source), "eval.js", es); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileExclusiveReadsManyRegs(b *testing.B) {
	var src strings.Builder
	const n = 32
	src.WriteString("function f(k) {\n")
	for i := range n {
		fmt.Fprintf(&src, "  let s%d = '';\n", i)
	}
	// Many instructions before the loop where before == 0.
	src.WriteString("  let acc = 0;\n")
	for i := range 200 {
		fmt.Fprintf(&src, "  acc = (acc + %d) | 0;\n", i)
	}
	src.WriteString("  for (let i = 0; i < k; i++) {\n")
	for i := range n {
		fmt.Fprintf(&src, "    s%d += 'a';\n", i)
	}
	src.WriteString("  }\n  return acc + s0.length;\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "excl.js"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompilePlainKeysOnly(b *testing.B) {
	var src strings.Builder
	for i := range 200 {
		fmt.Fprintf(&src, "var g%d = %d;\n", i, i)
	}
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		fn, err := compiler.CompileScript(nil, prog, "keys.js")
		if err != nil {
			b.Fatal(err)
		}
		if fn.NumCaches != 0 {
			b.Fatalf("NumCaches = %d, want 0", fn.NumCaches)
		}
	}
}

func BenchmarkCompileManyFunctionsAndBlocks(b *testing.B) {
	var src strings.Builder
	for i := range 100 {
		fmt.Fprintf(&src, "function f%d(a = 1) { let x = a; { const y = x + 1; { let z = y + 2; x = z; } } return x; }\n", i)
	}
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "funcs.js"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileExclusiveReadsManyHandlers(b *testing.B) {
	var src strings.Builder
	src.WriteString("function f(n) {\n  let s = '';\n  for (let i = 0; i < n; i++) {\n    s += 'x';\n")
	for i := range 120 {
		fmt.Fprintf(&src, "    try { g(%d); } catch (e) {}\n", i)
	}
	src.WriteString("  }\n  return s;\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "excl_handlers.js"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileCopySearchManyHandlers(b *testing.B) {
	var src strings.Builder
	src.WriteString("function f(n) {\n  let x = 1, y = 2, fn;\n  for (let i = 0; i < n; i++) {\n    if (i === 0) fn = () => x + y;\n")
	for i := range 120 {
		fmt.Fprintf(&src, "    try { g(%d); } catch (e) {}\n", i)
	}
	src.WriteString("    x = i;\n  }\n  return fn;\n}\n")
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compiler.CompileScript(nil, prog, "copy_handlers.js"); err != nil {
			b.Fatal(err)
		}
	}
}
