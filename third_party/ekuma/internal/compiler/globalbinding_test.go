// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// globalBindingOutcome is what one operation on a global identifier lets a program observe.
type globalBindingOutcome struct {
	// Events lists the callbacks in order.
	Events string

	// Result is the value of the operation, or the name of the exception's constructor.
	Result string

	// Own and Lexical are the own property of the global object and the global lexical binding
	// after the operation.
	Own     string
	Lexical string
}

// globalBindingPrelude defines what the cases share. Every callback moves the interpreter's
// stack, so that the operation has to find its registers again.
const globalBindingPrelude = `
	const events = [];
	let grown = 4096;
	function noop() {}
	function event(name) {
		noop(...Array(grown *= 2));
		events.push(name);
	}
	function declareLexical() { $262.evalScript("let binding = 'lexical';"); }
	function completion(f) {
		try { return String(f()); } catch (e) { return e.constructor.name; }
	}
	function ownState() {
		const d = Object.getOwnPropertyDescriptor(globalThis, "binding");
		return d ? typeof d.value === "object" ? "object" : String(d.value) : "absent";
	}
	function lexicalState() {
		// A var declaration conflicts with a lexical binding, initialized or not.
		if (completion(() => $262.evalScript("var binding;")) !== "SyntaxError") return "absent";
		const value = completion(() => (0, eval)("binding"));
		return value === "ReferenceError" ? "uninitialized" : value;
	}
`

// checkGlobalBinding runs op, statements that use the global identifier binding, and compares
// each run in a fresh realm with want. The runs differ in the compiler and in whether the call
// site is warm. binding is an own property of the global object until install runs.
func checkGlobalBinding(t *testing.T, install, op string, strict bool, want globalBindingOutcome) {
	t.Helper()
	var directive string
	if strict {
		directive = `"use strict";`
	}
	warmths := []bool{false, true}
	if strings.Contains(op, "delete binding") {
		// A delete has no inline cache.
		warmths = warmths[:1]
	}
	for _, warm := range warmths {
		var warmUp string
		if warm {
			// The last store keeps the shape that the caches remember.
			warmUp = "operate(); operate(); events.length = 0; globalThis.binding = 0;"
		}
		src := fmt.Sprintf(`%s
			function operate() { %s %s }
			globalThis.binding = 0;
			%s
			%s
			const result = completion(operate);
			JSON.stringify({Events: events.join(), Result: result, Own: ownState(), Lexical: lexicalState()});
		`, globalBindingPrelude, directive, op, warmUp, install)
		for _, conservative := range []bool{false, true} {
			var got globalBindingOutcome
			out, err := runAssignment(t.Name(), src, conservative)
			if err == nil {
				err = json.Unmarshal([]byte(out), &got)
			}
			if err != nil || got != want {
				t.Errorf("strict=%t warm=%t conservative=%t: got %+v (%v), want %+v", strict, warm, conservative, got, err, want)
			}
		}
	}
}

func TestGlobalBinding(t *testing.T) {
	const lazy = `Reflect.deleteProperty(globalThis, "binding");
		$262.setLazyPrototype(proto => {
			event("init");
			proto.binding = 1;
			declareLexical();
		});`
	for _, tc := range []struct {
		name string
		op   string
		want globalBindingOutcome

		// sloppyOnly marks an operation that strict code cannot express.
		sloppyOnly bool
	}{
		{
			name: "read/lazy prototype creates a lexical",
			op:   `return binding;`,
			want: globalBindingOutcome{
				Events:  "init",
				Result:  "lexical",
				Own:     "absent",
				Lexical: "lexical",
			},
		},
		{
			name: "typeof/lazy prototype creates a lexical",
			op:   `return typeof binding;`,
			want: globalBindingOutcome{
				Events:  "init",
				Result:  "string",
				Own:     "absent",
				Lexical: "lexical",
			},
		},
		{
			name: "assign/lazy prototype creates a lexical",
			op:   `return binding = 3;`,
			want: globalBindingOutcome{
				Events:  "init",
				Result:  "3",
				Own:     "absent",
				Lexical: "3",
			},
		},
		{
			name: "update/lazy prototype creates a lexical",
			op:   `return binding += "!";`,
			want: globalBindingOutcome{
				Events:  "init",
				Result:  "lexical!",
				Own:     "absent",
				Lexical: "lexical!",
			},
		},
		{
			name: "delete/lazy prototype creates a lexical",
			op:   `return delete binding;`,
			want: globalBindingOutcome{
				Events:  "init",
				Result:  "false",
				Own:     "absent",
				Lexical: "lexical",
			},
			sloppyOnly: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGlobalBinding(t, lazy, tc.op, false, tc.want)
			if !tc.sloppyOnly {
				checkGlobalBinding(t, lazy, tc.op, true, tc.want)
			}
		})
	}
}
