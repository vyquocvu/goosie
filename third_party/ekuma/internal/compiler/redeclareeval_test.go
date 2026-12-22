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

func TestRedeclaresManyDecls(t *testing.T) {
	t.Run("closure copy promotion with redeclared parameter", func(t *testing.T) {
		var src strings.Builder
		src.WriteString("function f(")
		const n = 25
		for i := range n {
			if i > 0 {
				src.WriteString(", ")
			}
			fmt.Fprintf(&src, "p%d", i)
		}
		src.WriteString(") {\n")
		src.WriteString("var a = () => p0, b = () => p10;\n")
		src.WriteString("var p10 = 99;\n")
		for i := range n {
			fmt.Fprintf(&src, "var v%d = %d;\n", i, i)
		}
		src.WriteString("return [a, b];\n}\n")
		f := compileF(t, src.String())
		if len(f.Protos) != 2 {
			t.Fatalf("protos: got %d, want 2", len(f.Protos))
		}
		if !f.Protos[0].Upvals[0].ByValue {
			t.Errorf("non-redeclared parameter p0 should be captured by value")
		}
		if f.Protos[1].Upvals[0].ByValue {
			t.Errorf("redeclared parameter p10 must not be captured by value")
		}
	})

	t.Run("forwardsArguments with many params", func(t *testing.T) {
		var params strings.Builder
		for i := range 24 {
			if i > 0 {
				params.WriteString(", ")
			}
			fmt.Fprintf(&params, "p%d", i)
		}
		fNoRedecl := compileF(t, fmt.Sprintf("function f(%s) { return arguments.length; }", params.String()))
		if got := countOps(fNoRedecl, bytecode.OpArguments); got != 0 {
			t.Errorf("no redecl: OpArguments got %d, want 0", got)
		}
		fRedecl := compileF(t, fmt.Sprintf("function f(%s) { var p20 = 1; return arguments.length; }", params.String()))
		if got := countOps(fRedecl, bytecode.OpArguments); got != 1 {
			t.Errorf("with redecl: OpArguments got %d, want 1", got)
		}
	})
}

func TestCompileEvalAnnexB(t *testing.T) {
	var src strings.Builder
	// v0..v19 are plain vars; f0..f19 are Annex B block-level functions;
	// v0 also has a block-level function of the same name (should NOT be annexBOnly or duplicated);
	// blocked is blocked by an outer lexical binding in the direct eval scope.
	for i := range 20 {
		fmt.Fprintf(&src, "var v%d = %d;\n", i, i)
	}
	src.WriteString("{ function v0() { return 1; } }\n")
	src.WriteString("{ function blocked() { return 2; } }\n")
	for i := range 20 {
		fmt.Fprintf(&src, "{ function f%d() { return %d; } }\n", i, i)
	}
	prog, err := parser.ParseScript(wtf8.String(src.String()), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("indirect sloppy eval", func(t *testing.T) {
		fn, err := compiler.CompileEval(nil, prog, len(prog.Source), "eval.js", &bytecode.EvalScope{})
		if err != nil {
			t.Fatal(err)
		}
		var annexB, globalVar int
		annexNames := map[wtf8.String]int{}
		globalNames := map[wtf8.String]int{}
		for _, in := range fn.Code {
			switch in.Op {
			case bytecode.OpDeclareAnnexB:
				annexB++
				annexNames[fn.Keys[in.B]]++
			case bytecode.OpDeclareGlobalVar:
				globalVar++
				globalNames[fn.Keys[in.A]]++
			}
		}
		// f0..f19 + blocked = 21 annexBOnly (v0 is already a var)
		if annexB != 21 {
			t.Errorf("OpDeclareAnnexB: got %d, want 21", annexB)
		}
		if annexNames["v0"] != 0 {
			t.Errorf("v0 should not use OpDeclareAnnexB when var v0 exists")
		}
		if globalNames["v0"] != 1 {
			t.Errorf("v0 OpDeclareGlobalVar count: got %d, want 1", globalNames["v0"])
		}
		if globalVar != 20 {
			t.Errorf("OpDeclareGlobalVar: got %d, want 20", globalVar)
		}
	})

	t.Run("direct sloppy eval with outer lexical block", func(t *testing.T) {
		es := &bytecode.EvalScope{
			VarDepth: 1,
			Vars: []bytecode.EvalVar{
				{Name: "blocked", Kind: bytecode.EvalVarLet, BlocksVar: true},
				{Name: "v1", Kind: bytecode.EvalVarVar, InVarEnv: true},
			},
		}
		fn, err := compiler.CompileEval(nil, prog, len(prog.Source), "eval.js", es)
		if err != nil {
			t.Fatal(err)
		}
		declared := map[wtf8.String]int{}
		assigned := map[wtf8.String]int{}
		for _, in := range fn.Code {
			if in.Op == bytecode.OpDeclareEvalVar {
				if in.C < 0 {
					declared[fn.Keys[in.A]]++
				} else {
					assigned[fn.Keys[in.A]]++
				}
			}
		}
		if declared["blocked"] != 0 || assigned["blocked"] != 0 {
			t.Errorf("blocked should not be declared or assigned in eval var scope")
		}
		if declared["v1"] != 0 {
			t.Errorf("v1 already in caller var env should not emit prolog OpDeclareEvalVar")
		}
		if declared["v0"] != 1 || assigned["v0"] != 1 {
			t.Errorf("v0 OpDeclareEvalVar (prolog, hoist): got (%d, %d), want (1, 1)", declared["v0"], assigned["v0"])
		}
		for i := range 20 {
			name := wtf8.String(fmt.Sprintf("f%d", i))
			if declared[name] != 1 || assigned[name] != 1 {
				t.Errorf("%s OpDeclareEvalVar (prolog, hoist): got (%d, %d), want (1, 1)", name, declared[name], assigned[name])
			}
		}
	})
}

func TestDirectEvalScopeSharing(t *testing.T) {
	var src strings.Builder
	src.WriteString("function f() {\n")
	for i := range 32 {
		fmt.Fprintf(&src, "  let v%d = %d;\n", i, i)
	}
	for i := range 20 {
		fmt.Fprintf(&src, "  eval('v%d');\n", i%32)
	}
	src.WriteString("  { let inner = 1; eval('inner'); eval('v0'); }\n")
	src.WriteString("}\n")
	f := compileF(t, src.String())
	if got := len(f.EvalScopes); got != 2 {
		t.Errorf("len(EvalScopes) = %d, want 2 (one per distinct lexical scope)", got)
	}
}

func TestDeclareAtInvalidatesSortedBindsCache(t *testing.T) {
	before, after := compiler.DeclareAtEvalScopesForTest()
	findIndex := func(es bytecode.EvalScope, name string) (int32, bool) {
		for _, v := range es.Vars {
			if v.Name == name {
				return v.Index, true
			}
		}
		return -1, false
	}
	if idx, ok := findIndex(before, "a"); !ok || idx != 0 {
		t.Errorf("before eval scope: a = (%d, %v), want (0, true)", idx, ok)
	}
	if idx, ok := findIndex(after, "a"); !ok || idx != 2 {
		t.Errorf("after declareAt eval scope: a = (%d, %v), want (2, true)", idx, ok)
	}
}
