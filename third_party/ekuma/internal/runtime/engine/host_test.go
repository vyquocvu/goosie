// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestFunctionSourceTextLimitAndDescription(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)

	// Native function with a long valid property name near the limit must throw RangeError
	// before allocating the concatenated source string.
	longName := "get " + strings.Repeat("a", 256)
	fn := cx.NewFunction(longName, func(cx *engine.ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
		return heap.Undefined
	}).Object()

	var threw bool
	func() {
		defer func() {
			if r := recover(); r != nil {
				threw = true
			}
		}()
		_ = engine.FunctionSourceTextLimited(cx, fn, 100)
	}()
	if !threw {
		t.Errorf("FunctionSourceTextLimited with limit=100 did not throw RangeError")
	}

	// ExceptionDescription must return a clipped preview without materializing the full source text.
	proxy := cx.ProxyCreate(heap.ObjectValue(fn), heap.ObjectValue(cx.NewOrdinaryObject()))
	desc := cx.ExceptionDescription(heap.ObjectValue(proxy), heap.Undefined, heap.Undefined)
	if !desc.IsString() {
		t.Fatalf("ExceptionDescription returned non-string: %v", desc)
	}
	got := string(desc.String())
	if !strings.HasPrefix(got, "function get aaaaa") || !strings.Contains(got, "...<omitted>...") || !strings.HasSuffix(got, " }") {
		t.Errorf("unexpected ExceptionDescription preview: %q", got)
	}
}
