// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestClobberAnalysisNestedChain(t *testing.T) {
	depth := 2900
	links := 128000
	if runtime.GOARCH == "wasm" {
		depth = 200
		links = 2000
	}
	var b strings.Builder
	b.WriteString("function f(x) { return ")
	for range depth {
		b.WriteString("x-(")
	}
	b.WriteString("0")
	for range links {
		b.WriteString("+1")
	}
	for range depth {
		b.WriteByte(')')
	}
	b.WriteString("; }")

	prog, err := parser.ParseScript(wtf8.String(b.String()), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var polls int
	if _, err := compiler.CompileScript(poll.Func(func() {
		polls++
	}), prog, "nested.js"); err != nil {
		t.Fatal(err)
	}
	if polls == 0 && runtime.GOARCH != "wasm" {
		t.Error("expected poll callback to be invoked during compilation")
	}
}

func TestLeftSkewedChainsConstantRegs(t *testing.T) {
	links := 130000
	if runtime.GOARCH == "wasm" {
		links = 2500
	}

	t.Run("BinarySub", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a, b) { return (a|0)")
		for range links {
			b.WriteString("-b")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("MemberChain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { return a")
		for range links {
			b.WriteString(".b")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("LogicalLoop", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { while (a")
		for range links {
			b.WriteString("&&a")
		}
		b.WriteString(") break; return a")
		for range 1000 {
			b.WriteString("||a")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("CallChain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { return a")
		for range links {
			b.WriteString("()")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("MethodCallChain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { return a")
		for range links / 2 {
			b.WriteString(".b()")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("TaggedTemplateChain", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { return a")
		for range links {
			b.WriteString("`x`")
		}
		b.WriteString("; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("BinaryAddStringValued", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(a) { let s = a")
		for range links {
			b.WriteString("+a")
		}
		b.WriteString(`+""; return s; }`)
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("LogicalNonStringValued", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f() { let x = 1")
		for range links {
			b.WriteString("&&1")
		}
		b.WriteString("; return x; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})

	t.Run("EvalsUnconditionally", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("let u = 1; function f(a) { while (a")
		for range links {
			b.WriteString("+a")
		}
		b.WriteString("+u) break; }")
		f := compileF(t, b.String())
		if f.NumRegs > 16 {
			t.Errorf("NumRegs = %d, want <= 16", f.NumRegs)
		}
	})
}

func TestWalkBinaryLogicalChainsPoll(t *testing.T) {
	chains := 1
	links := 32768
	if runtime.GOARCH == "wasm" {
		chains = 16
		links = 2048
	}
	for _, tc := range []struct {
		name string
		op   string
	}{
		{
			name: "Binary",
			op:   "+a",
		},
		{
			name: "Logical",
			op:   "&&a",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("function f(a) { var x;")
			for range chains {
				b.WriteString(" x = a")
				for range links {
					b.WriteString(tc.op)
				}
				b.WriteByte(';')
			}
			b.WriteString(" return x; }")

			prog, err := parser.ParseScript(wtf8.String(b.String()), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			type cancelSentinel struct{}
			var polls int
			var cancelled bool
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(cancelSentinel); ok {
							cancelled = true
							return
						}
						panic(r)
					}
				}()
				_, _ = compiler.CompileScript(poll.Func(func() {
					polls++
					if polls >= 2 {
						panic(cancelSentinel{})
					}
				}), prog, "chain.js")
			}()
			if !cancelled {
				t.Errorf("compilation of %d %d-link %s chain(s) did not cancel via poll (polls=%d)", chains, links, tc.name, polls)
			}
		})
	}
}
