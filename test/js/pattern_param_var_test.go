package js_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestPatternParamVarSameNameCandShape(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})

	src := `var cand = { m({pos: b = null} = {}) { let f; var g = 0, b = g + 5; let h = b; return h; } }; var candResult = cand.m();`
	if err := r.Run(src, "inline"); err != nil {
		t.Fatalf("Run cand shape: %v", err)
	}
	value, ok := r.Global("candResult")
	if !ok {
		t.Fatal("Global(candResult) not found")
	}
	if value.Kind != js.KindNumber || value.Num != 5 {
		t.Errorf("candResult = %+v, want number 5", value)
	}

	if err := r.Run(`function F({b}) { var b = 2; return b; } var minimalResult = F({b: 1});`, "inline2"); err != nil {
		t.Fatalf("Run minimal shape: %v", err)
	}
	value, ok = r.Global("minimalResult")
	if !ok {
		t.Fatal("Global(minimalResult) not found")
	}
	if value.Kind != js.KindNumber || value.Num != 2 {
		t.Errorf("minimalResult = %+v, want number 2", value)
	}
}

func TestCrossScriptLetRedeclarationIsolated(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})

	if err := r.Run(`let b = 1;`, "s1"); err != nil {
		t.Fatalf("Run s1: %v", err)
	}
	err := r.Run(`let b = 2;`, "s2")
	if err == nil {
		t.Fatal("Run s2: want already-declared error, got nil")
	}
	if !strings.Contains(err.Error(), "already been declared") {
		t.Errorf("Run s2 error = %v, want already-declared error", err)
	}
	if err := r.Run(`var seenB = b;`, "s3"); err != nil {
		t.Fatalf("Run s3: %v", err)
	}
	value, ok := r.Global("seenB")
	if !ok {
		t.Fatal("Global(seenB) not found")
	}
	if value.Kind != js.KindNumber || value.Num != 1 {
		t.Errorf("seenB = %+v, want number 1", value)
	}
}
