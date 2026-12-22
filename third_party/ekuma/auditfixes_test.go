// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma"
)

func evalScript(ctx context.Context, vm *ekuma.VM, src string) (ekuma.Value, error) {
	s, err := vm.ParseScript(ctx, "test.js", src)
	if err != nil {
		return ekuma.Undefined(), err
	}
	return s.Evaluate(ctx)
}

func TestScriptErrorValueMutation(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	sentinelA := errors.New("sentinel A")
	sentinelB := errors.New("sentinel B")

	if err := vm.Global().Set(ctx, "throwA", vm.FuncOf("throwA", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		return nil, sentinelA
	})); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(ctx, "throwB", vm.FuncOf("throwB", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		return nil, sentinelB
	})); err != nil {
		t.Fatal(err)
	}

	_, errA := evalScript(ctx, &vm, "throwA()")
	seA, ok := errors.AsType[*ekuma.ScriptError](errA)
	if !ok {
		t.Fatalf("Eval(throwA) err = %T, want *ScriptError", errA)
	}
	_, errB := evalScript(ctx, &vm, "throwB()")
	seB, ok := errors.AsType[*ekuma.ScriptError](errB)
	if !ok {
		t.Fatalf("Eval(throwB) err = %T, want *ScriptError", errB)
	}

	// Concurrent reads on an unmutated ScriptError must stay race-free.
	origMsg := seA.Error()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				if got := seA.Error(); got != origMsg {
					t.Errorf("concurrent Error() = %q, want %q", got, origMsg)
				}
				if !errors.Is(seA, sentinelA) {
					t.Errorf("concurrent Unwrap() lost sentinelA")
				}
			}
		})
	}
	wg.Wait()

	// Mutating seA.Value to another thrown error updates Error() and Unwrap().
	seA.Value = seB.Value
	if !errors.Is(seA, sentinelB) {
		t.Errorf("after Value reassignment: errors.Is(seA, sentinelB) = false, want true")
	}
	if errors.Is(seA, sentinelA) {
		t.Errorf("after Value reassignment: errors.Is(seA, sentinelA) = true, want false")
	}
	wantB := (&ekuma.ScriptError{
		Value: seB.Value,
	}).Error()
	if got := seA.Error(); got != wantB {
		t.Errorf("after Value reassignment: Error() = %q, want %q", got, wantB)
	}

	// Mutating seA.Value to zero Value clears Unwrap() and updates Error().
	seA.Value = ekuma.Value{}
	if seA.Unwrap() != nil {
		t.Errorf("after zeroing Value: Unwrap() = %v, want nil", seA.Unwrap())
	}
	wantZero := (&ekuma.ScriptError{}).Error()
	if got := seA.Error(); got != wantZero {
		t.Errorf("after zeroing Value: Error() = %q, want %q", got, wantZero)
	}
}

func TestExceptionDescriptionLargeFunction(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	// Large function body whose source exceeds 128 UTF-16 code units, including a
	// supplementary character near the end.
	src := "throw (function f() { /*" + strings.Repeat("a", 4096) + "😀*/ return 1; });"
	_, err := evalScript(ctx, &vm, src)
	se, ok := errors.AsType[*ekuma.ScriptError](err)
	if !ok {
		t.Fatalf("Eval err = %T, want *ScriptError", err)
	}
	msg := se.Error()
	if len(msg) > 256 {
		t.Errorf("ExceptionDescription length = %d, want clipped preview", len(msg))
	}
}

func TestBoundaryOverlappingSlices(t *testing.T) {
	ctx := t.Context()
	const n = 20000

	t.Run("SuffixChainValueOfAndCall", func(t *testing.T) {
		var vm ekuma.VM
		s := make([]any, n)
		for i := range n - 1 {
			s[i] = s[i+1:]
		}
		s[n-1] = 42

		var panicked bool
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
				}
			}()
			_ = vm.ValueOf(s)
		}()
		if !panicked {
			t.Errorf("ValueOf(overlapping suffix chain) did not panic on depth limit")
		}

		fn, err := evalScript(ctx, &vm, "(function(x) { return x; })")
		if err != nil {
			t.Fatal(err)
		}
		panicked = false
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
				}
			}()
			_, _ = fn.Invoke(ctx, s)
		}()
		if !panicked {
			t.Errorf("Call(overlapping suffix chain) did not panic on depth limit")
		}
	})

	t.Run("WideCyclicContainers", func(t *testing.T) {
		var vm ekuma.VM
		m := map[string]any{}
		a := make([]any, 2000)
		for i := range a {
			a[i] = m
		}
		m["self"] = a

		var panicked bool
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
				}
			}()
			_ = vm.ValueOf(a)
		}()
		if !panicked {
			t.Errorf("ValueOf(wide cyclic container) did not panic")
		}
	})
}

func TestPollingNewFunctionParams(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	if _, err := evalScript(ctx, &vm, `
		var chunk = "a".repeat(1 << 17);
		var args = [];
		for (var i = 0; i < 32; i++) args.push(chunk);
		args.push("");
	`); err != nil {
		t.Fatal(err)
	}
	var runErr error
	polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() {
		_, runErr = evalScript(ctx, &vm, `try { Function.apply(null, args); } catch (e) {}`)
	})
	if runErr != nil {
		t.Fatalf("Function.apply unexpected error: %v", runErr)
	}
	if polls < 10 {
		t.Errorf("CreateDynamicFunction polls = %d, want >= 10", polls)
	}
}

func TestPollingRegExpToStringSurrogateConcatAndASCIICase(t *testing.T) {
	ctx := t.Context()

	t.Run("RegExpToString", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := evalScript(ctx, &vm, `
			var fake = { source: "a".repeat(1 << 21), flags: "g" };
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() {
			_, runErr = evalScript(ctx, &vm, `RegExp.prototype.toString.call(fake).length`)
		})
		if runErr != nil {
			t.Fatalf("RegExp.prototype.toString unexpected error: %v", runErr)
		}
		if polls < 10 {
			t.Errorf("RegExp.prototype.toString polls = %d, want >= 10", polls)
		}
	})

	t.Run("SurrogatePairConcat", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := evalScript(ctx, &vm, `
			var a = "a".repeat(1 << 21) + "\uD800";
			var b = "\uDC00" + "b".repeat(1 << 21);
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() {
			_, runErr = evalScript(ctx, &vm, `(a + b).length`)
		})
		if runErr != nil {
			t.Fatalf("surrogate concat unexpected error: %v", runErr)
		}
		if polls < 10 {
			t.Errorf("surrogate concat polls = %d, want >= 10", polls)
		}
	})

	t.Run("MapASCIICaseLateChange", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := evalScript(ctx, &vm, `
			var sLower = "a".repeat(1 << 21) + "Z";
			var sUpper = "A".repeat(1 << 21) + "z";
		`); err != nil {
			t.Fatal(err)
		}
		for _, expr := range []string{"sLower.toLowerCase().length", "sUpper.toUpperCase().length"} {
			var runErr error
			polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() {
				_, runErr = evalScript(ctx, &vm, expr)
			})
			if runErr != nil {
				t.Fatalf("%s unexpected error: %v", expr, runErr)
			}
			if polls < 10 {
				t.Errorf("%s polls = %d, want >= 10", expr, polls)
			}
		}
	})

	t.Run("RegExpSplitCustomFlags", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := evalScript(ctx, &vm, `
			var bigFlags = "a".repeat(1 << 21);
			var rx = {
				constructor: {
					[Symbol.species]: function(_r, f) {
						return { exec() { return null; }, flags: f };
					},
				},
				get flags() { return bigFlags; },
			};
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() {
			_, runErr = evalScript(ctx, &vm, `RegExp.prototype[Symbol.split].call(rx, "hello")`)
		})
		if runErr != nil {
			t.Fatalf("RegExp[Symbol.split] custom flags unexpected error: %v", runErr)
		}
		if polls < 10 {
			t.Errorf("RegExp[Symbol.split] custom flags polls = %d, want >= 10", polls)
		}
	})
}
