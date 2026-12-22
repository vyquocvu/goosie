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

func TestPlainKeysSeparateFromCaches(t *testing.T) {
	t.Run("plain keys only have zero caches", func(t *testing.T) {
		var src strings.Builder
		for i := range 25 {
			fmt.Fprintf(&src, "var g%d = %d;\n", i, i)
		}
		prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		fn, err := compiler.CompileScript(nil, prog, "plain.js")
		if err != nil {
			t.Fatal(err)
		}
		if err := fn.Validate(); err != nil {
			t.Fatal(err)
		}
		if fn.NumCaches != 0 {
			t.Errorf("NumCaches = %d, want 0 (len(Keys) = %d)", fn.NumCaches, len(fn.Keys))
		}
		if len(fn.Keys) < 25 {
			t.Errorf("len(Keys) = %d, want >= 25", len(fn.Keys))
		}
	})

	t.Run("sites precede plain keys and OperandKey indices are adjusted", func(t *testing.T) {
		var src strings.Builder
		src.WriteString("function f(o) {\n")
		for i := range 20 {
			fmt.Fprintf(&src, "  g%d = o.p%d + g%d;\n", i, i%3, i)
		}
		src.WriteString("  return o.p0;\n}\n")
		prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
		if err != nil {
			t.Fatal(err)
		}
		script, err := compiler.CompileScript(nil, prog, "mixed.js")
		if err != nil {
			t.Fatal(err)
		}
		if err := script.Validate(); err != nil {
			t.Fatal(err)
		}
		fn := script.Protos[0]
		if fn.NumCaches == 0 || fn.NumCaches >= len(fn.Keys) {
			t.Fatalf("NumCaches = %d, len(Keys) = %d; want 0 < NumCaches < len(Keys)", fn.NumCaches, len(fn.Keys))
		}
		// Every OperandSite must be < NumCaches, and every OperandKey must be >= NumCaches.
		sawSite, sawKey := false, false
		for _, in := range fn.Code {
			ops := in.Op.Operands()
			check := func(kind bytecode.OperandKind, v int32) {
				switch kind {
				case bytecode.OperandSite:
					sawSite = true
					if int(v) >= fn.NumCaches {
						t.Errorf("%v site index %d >= NumCaches (%d)", in.Op, v, fn.NumCaches)
					}
				case bytecode.OperandKey:
					sawKey = true
					if int(v) < fn.NumCaches || int(v) >= len(fn.Keys) {
						t.Errorf("%v key index %d outside [%d, %d)", in.Op, v, fn.NumCaches, len(fn.Keys))
					}
				}
			}
			check(ops.A, in.A)
			check(ops.B, in.B)
			check(ops.C, in.C)
		}
		if !sawSite || !sawKey {
			t.Errorf("sawSite=%t, sawKey=%t; want both true", sawSite, sawKey)
		}
	})
}
