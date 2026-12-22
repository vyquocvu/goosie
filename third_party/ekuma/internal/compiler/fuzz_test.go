// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"errors"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func FuzzCompileAndValidate(f *testing.F) {
	seeds := []string{
		"var a = 1; let [b, {c = 2}] = d; const e = (x) => a ?? b + c + x;",
		"class A extends B { static #x = 1; #y = 2; constructor() { super(); } get y() { return this.#y; } static { A.z = A.#x; } }",
		"async function* gen(a = 1, ...b) { for await (const x of b) { yield* x; } return a; }",
		"outer: for (var i = 0; i < 10; i++) { switch (i) { case 1: continue outer; default: break outer; } }",
		"try { with (o) { eval('x'); } } catch ({message}) { throw message; } finally { debugger; }",
		"function f(a) { let b = 1; return () => (a += b, a); }",
		"a?.b?.[c]?.(d) ?? (e &&= f) || (g ||= h);",
		"import a, {b as c} from 'm'; export default class {}; export const x = a + c;",
		"'use strict'; let x = 1; { let x = 2; const f = () => x; }",
		"for (const [k, v] of items) { obj[k] = `${v}`; }",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 16<<10 {
			t.Skip("too long")
		}
		src := wtf8.FromValidUTF8(nil, text)
		if prog, err := parser.ParseScript(src, parser.Options{}); err == nil {
			fn, err := compiler.CompileScript(nil, prog, "fuzz.js")
			if err != nil {
				if _, ok := errors.AsType[*compiler.Error](err); !ok {
					t.Fatalf("CompileScript unexpected error type %T: %v", err, err)
				}
			} else if err := fn.Validate(); err != nil {
				t.Fatalf("CompileScript produced invalid bytecode: %v", err)
			}
		}
		if prog, err := parser.ParseModule(src, parser.Options{}); err == nil {
			fn, _, err := compiler.CompileModule(nil, prog, "fuzz.mjs")
			if err != nil {
				if _, ok := errors.AsType[*compiler.Error](err); !ok {
					t.Fatalf("CompileModule unexpected error type %T: %v", err, err)
				}
			} else if err := fn.Validate(); err != nil {
				t.Fatalf("CompileModule produced invalid bytecode: %v", err)
			}
		}
	})
}
