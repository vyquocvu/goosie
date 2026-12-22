// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"runtime"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestAsyncDisposableStackReleasesStorageWhileAwaiting(t *testing.T) {
	cx := newTestContext(t)
	slow := evalHelperTestScript(t, cx, "slow.js", `
		const gate = Promise.withResolvers();
		let first = true;
		() => {
			if (!first) return new Promise(() => {});
			first = false;
			return gate.promise;
		}
	`)
	dc := engine.NewDisposeCapability()
	cx.Run(func() {
		cx.AddDisposableResource(dc, heap.Undefined, engine.AsyncDispose, slow.Object())
		cx.AddDisposableResource(dc, heap.Undefined, engine.AsyncDispose, slow.Object())
		for range 256 {
			cx.AddDisposableResource(dc, heap.Undefined, engine.AsyncDispose, nil)
		}
	})
	peak := engine.DisposeStackStorage(dc)
	var done bool
	cx.Run(func() {
		cx.DisposeResources(dc, heap.Undefined, false, func(*engine.ExecutionContext, heap.Value, bool) { done = true })
	})
	if done {
		t.Fatal("disposal did not suspend")
	}
	runtime.GC()
	if peak.Value() != nil {
		t.Error("suspended disposal retained the peak stack")
	}
	last := engine.DisposeStackStorage(dc)
	evalHelperTestScript(t, cx, "resume.js", "gate.resolve()")
	if done {
		t.Error("disposal completed before the last disposer resolved")
	}
	runtime.GC()
	if last.Value() != nil {
		t.Error("last disposer retained the empty stack")
	}
	runtime.KeepAlive(dc)
}
