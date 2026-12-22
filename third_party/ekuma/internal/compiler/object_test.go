// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestObjectLiteralCapacity(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int32
	}{
		{
			name: "distinct store names",
			body: "var o; o = {}; o.a = 1; o.a = 2; o.b = true;",
			want: 2,
		},
		{
			name: "stop at overwrite",
			body: "var o = {}; o.a = 1; o = null; o.b = 2;",
			want: 1,
		},
		{
			name: "stores of a variable with appends",
			body: `var r = ""; for (var i = 0; i < 3; i++) r += "x"; var o = {}; o.a = r; o.b = r;`,
			want: 2,
		},
		{
			name: "keep literal hint",
			body: "var o = {get g() {}, a: 1}; o.b = 2; o.c = 3;",
			want: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(`function f() { "use strict"; `+tt.body+` }`), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			f, err := compiler.CompileScript(nil, prog, "test.js")
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range f.Protos[0].Code {
				if in.Op == bytecode.OpNewObject {
					if in.C != tt.want {
						t.Errorf("object literal capacity = %d, want %d", in.C, tt.want)
					}
					return
				}
			}
			t.Error("missing OpNewObject")
		})
	}
}

func TestFusedObjectLiterals(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantFuse bool
	}{
		{name: "1 prop", body: "return {a: 1};", wantFuse: true},
		{name: "2 props", body: "return {left: 1, right: 2};", wantFuse: true},
		{name: "3 props", body: "return {a: 1, b: 2, c: 3};", wantFuse: true},
		{name: "4 props", body: "return {a: 1, b: 2, c: 3, d: 4};", wantFuse: true},
		{name: "0 props", body: "return {};", wantFuse: false},
		{name: "5 props", body: "return {a: 1, b: 2, c: 3, d: 4, e: 5};", wantFuse: false},
		{name: "computed key", body: "var k = 'a'; return {[k]: 1};", wantFuse: false},
		{name: "getter", body: "return {get a() { return 1; }, b: 2};", wantFuse: false},
		{name: "setter", body: "return {set a(v) {}, b: 2};", wantFuse: false},
		{name: "method", body: "return {m() {}, b: 2};", wantFuse: false},
		{name: "proto", body: "return {__proto__: null, a: 1};", wantFuse: false},
		{name: "duplicate key", body: "return {a: 1, b: 2, a: 3};", wantFuse: false},
		{name: "index key", body: "return {0: 1, a: 2};", wantFuse: false},
		{name: "spread", body: "var x = {}; return {...x, a: 1};", wantFuse: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(`function f() { `+tt.body+` }`), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			f, err := compiler.CompileScript(nil, prog, "test.js")
			if err != nil {
				t.Fatal(err)
			}
			var hasFused, hasNewObject bool
			for _, in := range f.Protos[0].Code {
				if in.Op == bytecode.OpNewObjectLit {
					hasFused = true
				}
				if in.Op == bytecode.OpNewObject {
					hasNewObject = true
				}
			}
			if hasFused != tt.wantFuse {
				t.Errorf("OpNewObjectLit = %t, want %t", hasFused, tt.wantFuse)
			}
			if !tt.wantFuse && !hasNewObject {
				t.Errorf("expected OpNewObject when not fused")
			}
		})
	}
}
