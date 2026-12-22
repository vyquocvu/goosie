// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestPollAssignSources(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	assign, err := runScript(cx, "assign", "Object.assign")
	if err != nil {
		t.Fatal(err)
	}
	args := make([]heap.Value, poll.Interval+1)
	args[0] = heap.ObjectValue(cx.NewOrdinaryObject())
	source := heap.ObjectValue(cx.NewOrdinaryObject())
	for i := 1; i < len(args); i += 2 {
		args[i] = source
	}
	p := engine.PollerOf(cx)
	cx.Run(func() {
		heap.PollerStartPollWatchdog(p, 0, nil)
		cx.Call(assign.Object(), heap.Undefined, args...)
		count, _ := heap.PollerStopPollWatchdog(p)
		if count == 0 {
			t.Error("Object.assign did not poll while skipping nullish and plain sources")
		}
	})
}
