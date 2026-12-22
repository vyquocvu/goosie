// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
)

func TestMaxStackSlotsLimit(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	engine.SetMaxStackSlots(cx, 1024)

	v, err := runScript(cx, "stacklimit.js", `
		var caught = null;
		function f(n) {
			var a = 1, b = 2, c = 3, d = 4;
			if (n <= 0) return a + b + c + d;
			return f(n - 1);
		}
		try {
			f(500);
		} catch (e) {
			caught = e;
		}
		caught;
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if !v.IsObject() {
		t.Fatalf("caught = %v, want RangeError object", v)
	}
	if got, want := cx.ProtoOf(v.Object()), cx.Intrinsic(engine.ErrorPrototypeIntrinsic(engine.ErrorKindRange)); got != want {
		t.Errorf("caught prototype = %v, want RangeError.prototype", got)
	}

	stackLen, stackHigh := engine.StackState(cx)
	if stackHigh > stackLen {
		t.Errorf("stackHigh (%d) > stackLen (%d)", stackHigh, stackLen)
	}
	if stackLen > 1024 {
		t.Errorf("stackLen (%d) > maxStackSlots (1024)", stackLen)
	}

	// Verify the VM remains usable after hitting the value-stack ceiling.
	v, err = runScript(cx, "recover.js", `f(5)`)
	if err != nil {
		t.Fatalf("subsequent runScript: %v", err)
	}
	if !v.IsNumber() || v.Number() != 10 {
		t.Errorf("f(5) = %v, want 10", v)
	}
}

func TestOversizedStackReleasedOnExit(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	v, err := runScript(cx, "release.js", `
		function f(n) {
			var a0 = 0, a1 = 1, a2 = 2, a3 = 3, a4 = 4, a5 = 5, a6 = 6, a7 = 7;
			var a8 = 8, a9 = 9, a10 = 10, a11 = 11, a12 = 12, a13 = 13, a14 = 14, a15 = 15;
			if (n <= 0) return a0 + a15;
			return f(n - 1) + a1;
		}
		f(4000);
	`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if !v.IsNumber() || v.Number() != 4015 {
		t.Errorf("f(4000) = %v, want 4015", v)
	}
	stackLen, stackHigh := engine.StackState(cx)
	if stackLen >= 1<<16 || stackHigh != 0 {
		t.Errorf("after exit: stackLen=%d stackHigh=%d, want < 65536 and 0", stackLen, stackHigh)
	}
}
