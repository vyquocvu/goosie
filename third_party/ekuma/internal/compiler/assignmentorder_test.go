// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func runAssignment(file, src string, conservative bool) (string, error) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	compile := func(file string, source wtf8.String) (*engine.Script, error) {
		if !conservative {
			return cx.ParseScript(nil, file, source)
		}
		p, err := parser.ParseScript(source, parser.Options{})
		if err != nil {
			return nil, err
		}
		code, err := compiler.CompileConservativeScript(nil, p, file)
		if err != nil {
			return nil, err
		}
		return cx.NewScript(code), nil
	}
	eval := cx.NewFunction("evalScript", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		var input wtf8.String
		if len(args) > 0 {
			input = cx.ToString(args[0])
		}
		s, err := compile("evalScript", input)
		if err != nil {
			cx.ThrowSyntaxError(err.Error())
		}
		return s.CallScript()
	})
	lazy := cx.NewFunction("setLazyPrototype", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		init := args[0].Object()
		global := cx.GlobalObject().Object()
		proto := cx.NewLazyObject(cx.ProtoOf(global), func(cx *engine.ExecutionContext, o *value.Object) {
			cx.Call(init, value.Undefined, value.ObjectValue(o))
		})
		return value.Bool(cx.SetPrototypeOf(global, proto))
	})
	host := value.ObjectValue(cx.NewOrdinaryObject())
	if err := cx.HostSet(host, cx.NewString("evalScript"), eval); err != nil {
		return "", err
	}
	if err := cx.HostSet(host, cx.NewString("setLazyPrototype"), lazy); err != nil {
		return "", err
	}
	if err := cx.HostSet(cx.GlobalObject(), cx.NewString("$262"), host); err != nil {
		return "", err
	}
	for _, name := range []string{"sta", "assert"} {
		file := "../jstest/testdata/harness/test262-" + name + ".js"
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		s, err := cx.ParseScript(nil, file, wtf8.FromValidUTF8(nil, string(b)))
		if err != nil {
			return "", err
		}
		if _, _, err := s.ScriptEvaluation(); err != nil {
			return "", err
		}
	}
	s, err := compile(file, wtf8.FromValidUTF8(nil, src))
	if err != nil {
		return "", err
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		return "", err
	}
	return string(cx.ToString(v)), nil
}

// compareAssignment runs src in fresh realms and checks each completion against want.
// Fixtures can also use assert.sameValue and $262.evalScript in the same realm.
func compareAssignment(t *testing.T, src, want string) {
	t.Helper()
	normal, normalErr := runAssignment(t.Name(), src, false)
	conservative, conservativeErr := runAssignment(t.Name(), src, true)
	if normalErr != nil || conservativeErr != nil || normal != want || conservative != want {
		t.Errorf("normal: %q (%v)\nconservative: %q (%v)\nwant: %q\nsource:\n%s",
			normal, normalErr, conservative, conservativeErr, want, src)
	}
}

func TestAssignmentOrderFixtures(t *testing.T) {
	for _, path := range []string{
		"assignment/strict-global-reference-before-coercion",
		"captured-variables/operand-before-unary-coercion",
		"captured-variables/operand-before-global-getter",
		"assignment/destructuring-source-assigned-to-target",
		"assignment/computed-read-after-key-coercion",
		"assignment/destructuring-resolves-global-before-getter",
		"assignment/unresolvable-name-before-global-lexical",
		"proxy/global-assignment-around-getter",
		"assignment/member-reference-before-getter",
		"assignment/throwing-setter-preserves-destination",
		"destructuring/bindings-written-once-by-each-step",
	} {
		b, err := os.ReadFile("../../testdata/scripts/" + path + ".js")
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, strict := range []bool{false, true} {
			if strict && strings.Contains(src, "flags: [noStrict") || !strict && strings.Contains(src, "flags: [onlyStrict") {
				continue
			}
			t.Run(fmt.Sprintf("%s/strict=%t", path, strict), func(t *testing.T) {
				program := src
				if strict {
					program = "\"use strict\";\n" + program
				}
				compareAssignment(t, program, "undefined")
			})
		}
	}
}

func TestDefaultParamIntermediateNotVisibleInArguments(t *testing.T) {
	compareAssignment(t, `
		function f1(a = (1 && f1.arguments[0])) { return a; }
		function f2(a = (1, f2.arguments[0])) { return a; }
		String(f1()) + "," + String(f2());
	`, "undefined,undefined")
}
