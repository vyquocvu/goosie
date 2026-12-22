// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"runtime"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma"
)

func TestRejectedDynamicSource(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	if _, err := runScript(ctx, &vm, "setup.js", `
		const huge = ")" + " ".repeat((8 << 20) - 1);
		const AsyncFunction = (async function() {}).constructor;
		const sr = new ShadowRealm();
	`); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`new Function("{{{", huge)`,
		`new AsyncFunction("{{{", huge)`,
		`new RegExp(huge, "!")`,
		`new RegExp("", huge)`,
		`new RegExp(huge)`,
		`eval(huge)`,
		`(0, eval)(huge)`,
		`sr.evaluate(huge)`,
	} {
		t.Run(expr, func(t *testing.T) {
			script, err := vm.ParseScript(ctx, "reject.js", "try { "+expr+"; false } catch (e) { e instanceof SyntaxError }")
			if err != nil {
				t.Fatal(err)
			}
			var got ekuma.Value
			_, gap := ekuma.MeasureVMPoll(&vm, 0, func() {
				got, err = script.Evaluate(ctx)
			})
			if err != nil || !got.Bool() {
				t.Errorf("expected SyntaxError, got %v, %v", got, err)
			}
			if gap > 1<<20 {
				t.Errorf("allocated %d bytes between polls while rejecting input", gap)
			}
		})
	}
}

func TestDynamicSourceReleasesParent(t *testing.T) {
	ctx := t.Context()
	for name, expr := range map[string]string{
		"RegExp":      "new RegExp(src)",
		"eval":        "eval(src)",
		"indirect":    "(0, eval)(src)",
		"ShadowRealm": "sr.evaluate(src)",
	} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			parent, result := func() (weak.Pointer[byte], ekuma.Value) {
				// Keep the slice large enough to share its parent's backing.
				text := `"({keyName: 'root literal'}); () => 'nested literal'" + " ".repeat(64 << 10)`
				if name == "RegExp" {
					text = `"a".repeat((1 << 20) + 1)`
				}
				pair, err := runScript(ctx, &vm, "compile.js", `
					const sr = new ShadowRealm();
					(() => {
						const text = `+text+`;
						const huge = "x".repeat(text.length) + text;
						const src = huge.slice(text.length);
						return [huge, src, `+expr+`];
					})()
				`)
				if err != nil {
					t.Fatal(err)
				}
				big, err := pair.Get(ctx, "0")
				if err != nil {
					t.Fatal(err)
				}
				src, err := pair.Get(ctx, "1")
				if err != nil || !ekuma.StringsAlias(big, src) {
					t.Fatalf("expected a shared input slice, got %v", err)
				}
				result, err := pair.Get(ctx, "2")
				if err != nil {
					t.Fatal(err)
				}
				return weak.Make(ekuma.RawStringData(big)), result
			}()
			waitWeakCollected(t, parent, "dynamic source parent")
			runtime.KeepAlive(result)
			runtime.KeepAlive(&vm)
		})
	}
}

func TestRegExpCacheHitAllocations(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	if _, err := runScript(ctx, &vm, "setup.js", `const pattern = "[" + "a".repeat(100 << 10) + "]";`); err != nil {
		t.Fatal(err)
	}
	allocs := func(expr string) float64 {
		script, err := vm.ParseScript(ctx, "regexp.js", expr)
		if err != nil {
			t.Fatal(err)
		}
		return testing.AllocsPerRun(20, func() {
			if _, err := script.Evaluate(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
	if empty, large := allocs("new RegExp()"), allocs("new RegExp(pattern)"); large > empty {
		t.Errorf("RegExp cache hit allocations = %v, want at most %v", large, empty)
	}
}
