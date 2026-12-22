// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"runtime"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
)

func TestConcatReleasesConsumedInputs(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	iter := evalTestScript(t, cx, "concat.js", `
		const iter = Iterator.concat(...Array(256).fill([]), [1], [2]);
		iter
	`)
	peak := builtin.ConcatInputStorage(iter)
	evalTestScript(t, cx, "first.js", `if (iter.next().value !== 1) throw 1`)
	runtime.GC()
	if peak.Value() != nil {
		t.Error("concat retained the initial input array with one input left")
	}
	last := builtin.ConcatInputStorage(iter)
	evalTestScript(t, cx, "last.js", `if (iter.next().value !== 2) throw 2`)
	runtime.GC()
	if last.Value() != nil {
		t.Error("concat retained the input array while yielding the last input")
	}
	runtime.KeepAlive(iter)
}
