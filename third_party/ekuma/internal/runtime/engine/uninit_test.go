// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
)

func TestUninitPoisonCatchesBrokenTrimClear(t *testing.T) {
	if !engine.ValidateExec {
		t.Skip("requires -tags=ekumavalidate")
	}
	cx := newTestContext(t)
	// Return register 1 without writing it, with NumClear set one slot too low (1 instead of 2)
	// so register 1 is poisoned with UninitPoison on frame entry.
	f := &bytecode.Func{
		Name: "brokenTrimClear",
		File: "uninit.js",
		Code: []bytecode.Instr{
			{Op: bytecode.OpReturn, A: 1},
		},
		NumRegs:  2,
		NumClear: 1,
	}
	s := engine.BindScriptFunc(cx, f)
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic from reading uninitialized register under ekumavalidate, got none")
		}
	}()
	_, _, _ = s.ScriptEvaluation()
}
