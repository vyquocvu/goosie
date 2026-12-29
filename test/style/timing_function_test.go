package style_test

import (
	"math"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
)

func TestTransitionTimingFunctionStepsComputedStyle(t *testing.T) {
	s := styleFor(t,
		`<html><body><div class="box">x</div></body></html>`,
		`.box { transition: background-color 1s steps(4, jump-start) }`, "div")
	if len(s.Transitions) != 1 {
		t.Fatalf("got %d transitions, want 1", len(s.Transitions))
	}
	timing := s.Transitions[0].Timing
	if got := timing.Eval(0.25); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("steps(4, jump-start).Eval(0.25) = %v, want 0.5", got)
	}
	if got := timing.Eval(0.1); math.Abs(got-0.25) > 1e-9 {
		t.Errorf("steps(4, jump-start).Eval(0.1) = %v, want 0.25", got)
	}
}

func TestTransitionTimingFunctionCubicBezierComputedStyle(t *testing.T) {
	s := styleFor(t,
		`<html><body><div class="box">x</div></body></html>`,
		`.box { transition: opacity 1s cubic-bezier(0, 0, 1, 1) }`, "div")
	if len(s.Transitions) != 1 {
		t.Fatalf("got %d transitions, want 1", len(s.Transitions))
	}
	timing := s.Transitions[0].Timing
	for _, v := range []float64{0.2, 0.5, 0.8} {
		if got := timing.Eval(v); math.Abs(got-v) > 1e-6 {
			t.Errorf("cubic-bezier(0,0,1,1).Eval(%v) = %v, want %v", v, got, v)
		}
	}
}

func TestAnimationTimingFunctionStepsComputedStyle(t *testing.T) {
	s := styleFor(t,
		`<html><body><div class="box">x</div></body></html>`,
		`.box { animation: pulse 4s steps(2, end) }`, "div")
	if got := s.AnimationTimingFunc().Eval(0.25); math.Abs(got-0) > 1e-9 {
		t.Errorf("steps(2, end).Eval(0.25) = %v, want 0", got)
	}
	if got := s.AnimationTimingFunc().Eval(0.75); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("steps(2, end).Eval(0.75) = %v, want 0.5", got)
	}
}

func TestParseTimingFuncStepsAndCubicBezier(t *testing.T) {
	if got := css.ParseTimingFunc("steps(4)"); got != css.ParseTimingFunc("steps(4, end)") {
		t.Error("steps(4) did not default to end")
	}
	if got := css.ParseTimingFunc("cubic-bezier(0.1, 0.2, 0.3, 0.4)"); got.Eval(0.5) <= 0 || got.Eval(0.5) >= 1 {
		t.Errorf("cubic-bezier eval out of range: %v", got.Eval(0.5))
	}
	if got := css.ParseTimingFunc("steps(0, end)"); got != css.TimingEase {
		t.Error("steps(0) should fall back to ease")
	}
	if got := css.ParseTimingFunc("cubic-bezier(1.5, 0, 0, 1)"); got != css.TimingEase {
		t.Error("cubic-bezier with out-of-range x should fall back to ease")
	}
}
