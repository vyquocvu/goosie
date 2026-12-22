// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package json_test

import (
	"context"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/json"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func isJSONSpace(s wtf8.String) bool {
	for i := range len(s) {
		switch s[i] {
		case ' ', '\t', '\n', '\r':
		default:
			return false
		}
	}
	return true
}

func FuzzJSONParseAndStringify(f *testing.F) {
	seeds := []struct {
		data  string
		space string
	}{
		{data: `null`, space: ""},
		{data: `true`, space: "  "},
		{data: `false`, space: "\t"},
		{data: `0`, space: ""},
		{data: `-0`, space: ""},
		{data: `1.23456789e-10`, space: "  "},
		{data: `"hello\n\t\"\\\u0041\uD83D\uDE00\uD800\uDC00"`, space: ""},
		{data: `{"a":[1,2,3],"b":{"c":true,"d":null,"e":""}}`, space: "  "},
		{data: `[[[]],{},[1,-2,3.5,"x"]]`, space: "---"},
		{data: `{"__proto__":1,"a":2}`, space: " "},
		{data: `{invalid`, space: ""},
		{data: `1 2`, space: ""},
	}
	for _, s := range seeds {
		f.Add(s.data, s.space)
	}
	f.Fuzz(func(t *testing.T, data, space string) {
		if len(data) > 64<<10 || len(space) > 32 {
			t.Skip("too long")
		}
		wdata := wtf8.FromValidUTF8(nil, data)
		wspace := wtf8.FromValidUTF8(nil, space)

		cx, host := engine.NewExecutionContext(nil)
		builtin.Install(cx)
		timer := time.AfterFunc(50*time.Millisecond, func() {
			host.Interrupt(context.DeadlineExceeded)
		})
		defer timer.Stop()

		var p json.Parser
		var s json.Stringifier

		// Exercise JSON.rawJSON and verify stringify preserves valid raw JSON verbatim.
		rawFn := cx.NewFunction("rawJSON", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			raw := json.RawJSON(cx, cx.NewString(wdata))
			if !json.IsRawJSON(raw) {
				t.Errorf("IsRawJSON(%q) = false, want true", wdata)
			}
			out := s.Stringify(cx, raw, value.Undefined, value.Undefined)
			if !out.IsString() || out.String() != wdata {
				t.Errorf("Stringify(RawJSON(%q)) = %v, want %q", wdata, out, wdata)
			}
			return value.Undefined
		})
		_, _ = cx.HostCall(rawFn, value.Undefined, nil)
		if host.Interrupted() {
			return
		}

		// Exercise JSON.parse -> JSON.stringify round-trip stability.
		parseFn := cx.NewFunction("parse", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			return p.Parse(cx, wdata)
		})
		v, err := cx.HostCall(parseFn, value.Undefined, nil)
		if err != nil {
			return
		}

		stringifyCompact := cx.NewFunction("stringifyCompact", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			return s.Stringify(cx, v, value.Undefined, value.Undefined)
		})
		str1, err := cx.HostCall(stringifyCompact, value.Undefined, nil)
		if err != nil {
			return
		}
		if !str1.IsString() {
			t.Fatalf("Stringify(Parse(%q)) returned non-string %v", wdata, str1)
		}

		reparseFn := cx.NewFunction("reparse", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			v2 := p.Parse(cx, str1.String())
			return s.Stringify(cx, v2, value.Undefined, value.Undefined)
		})
		str2, err := cx.HostCall(reparseFn, value.Undefined, nil)
		if err != nil {
			if host.Interrupted() {
				return
			}
			t.Fatalf("round-trip Parse/Stringify failed: %v", err)
		}
		if !str2.IsString() || str2.String() != str1.String() {
			t.Errorf("round-trip mismatch: got %q, want %q", str2.String(), str1.String())
		}

		if len(wspace) > 0 {
			stringifyIndent := cx.NewFunction("stringifyIndent", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
				return s.Stringify(cx, v, value.Undefined, cx.NewString(wspace))
			})
			indented, err := cx.HostCall(stringifyIndent, value.Undefined, nil)
			if err == nil && indented.IsString() && isJSONSpace(wspace) {
				reparseIndented := cx.NewFunction("reparseIndented", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
					v3 := p.Parse(cx, indented.String())
					return s.Stringify(cx, v3, value.Undefined, value.Undefined)
				})
				str3, err := cx.HostCall(reparseIndented, value.Undefined, nil)
				if err != nil {
					if host.Interrupted() {
						return
					}
					t.Fatalf("indented round-trip Parse/Stringify failed: %v", err)
				}
				if !str3.IsString() || str3.String() != str1.String() {
					t.Errorf("indented round-trip mismatch: got %q, want %q", str3.String(), str1.String())
				}
			}
		}
	})
}
