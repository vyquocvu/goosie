package css_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
)

func TestParseAnimationShorthandListSplitsItems(t *testing.T) {
	list := css.ParseAnimationShorthandList("a 1s ease 2s infinite alternate forwards, b 3s linear")
	if list.Count() != 2 {
		t.Fatalf("Count() = %d, want 2", list.Count())
	}
	wantNames := []string{"a", "b"}
	for i, want := range wantNames {
		if got := list.At(i).Name; got != want {
			t.Errorf("At(%d).Name = %q, want %q", i, got, want)
		}
	}
	if got := list.At(0).Duration; got != time.Second {
		t.Errorf("At(0).Duration = %v, want 1s", got)
	}
	if got := list.At(1).Duration; got != 3*time.Second {
		t.Errorf("At(1).Duration = %v, want 3s", got)
	}
	if got := list.At(0).Delay; got != 2*time.Second {
		t.Errorf("At(0).Delay = %v, want 2s", got)
	}
	if got := list.At(0).IterCount; got != 0 {
		t.Errorf("At(0).IterCount = %d, want 0 (infinite)", got)
	}
	if got := list.At(1).IterCount; got != 1 {
		t.Errorf("At(1).IterCount = %d, want 1", got)
	}
	if got := list.At(0).Direction; got != css.AnimAlternate {
		t.Errorf("At(0).Direction = %v, want alternate", got)
	}
	if got := list.At(0).FillMode; got != css.FillForwards {
		t.Errorf("At(0).FillMode = %v, want forwards", got)
	}
	if got := list.At(0).Timing; got != css.TimingEase {
		t.Errorf("At(0).Timing = %v, want ease", got)
	}
	if got := list.At(1).Timing; got != css.TimingLinear {
		t.Errorf("At(1).Timing = %v, want linear", got)
	}
}

func TestParseAnimationShorthandListDurationBeforeDelay(t *testing.T) {
	list := css.ParseAnimationShorthandList("x 200ms 100ms")
	if list.Count() != 1 {
		t.Fatalf("Count() = %d, want 1", list.Count())
	}
	a := list.At(0)
	if a.Duration != 200*time.Millisecond {
		t.Errorf("Duration = %v, want 200ms", a.Duration)
	}
	if a.Delay != 100*time.Millisecond {
		t.Errorf("Delay = %v, want 100ms", a.Delay)
	}
}

func TestParseAnimationShorthandListKeepsFunctionCommas(t *testing.T) {
	list := css.ParseAnimationShorthandList("a 1s cubic-bezier(0.1, 0.2, 0.3, 0.4), b 2s steps(4, end)")
	if list.Count() != 2 {
		t.Fatalf("Count() = %d, want 2", list.Count())
	}
	if got := list.At(0).Name; got != "a" {
		t.Errorf("At(0).Name = %q, want a", got)
	}
	if got := list.At(0).Timing.Eval(0.5); got < 0 || got > 1 {
		t.Errorf("At(0).Timing.Eval(0.5) = %v, want in [0,1]", got)
	}
	if got := list.At(1).Name; got != "b" {
		t.Errorf("At(1).Name = %q, want b", got)
	}
}

func TestParseAnimationLonghandLists(t *testing.T) {
	names := css.ParseAnimationNameList("a, b , c")
	if len(names) != 3 || names[0] != "a" || names[1] != "b" || names[2] != "c" {
		t.Errorf("ParseAnimationNameList = %v, want [a b c]", names)
	}
	durations := css.ParseAnimationDurationList("1s, 250ms")
	if len(durations) != 2 || durations[0] != time.Second || durations[1] != 250*time.Millisecond {
		t.Errorf("ParseAnimationDurationList = %v, want [1s 250ms]", durations)
	}
	counts := css.ParseAnimationIterationList("infinite, 2")
	if len(counts) != 2 || counts[0] != 0 || counts[1] != 2 {
		t.Errorf("ParseAnimationIterationList = %v, want [0 2]", counts)
	}
	states := css.ParseAnimationPlayStateList("paused, running")
	if len(states) != 2 || states[0] != "paused" || states[1] != "running" {
		t.Errorf("ParseAnimationPlayStateList = %v, want [paused running]", states)
	}
}

func TestAnimationListRepeatsShorterLists(t *testing.T) {
	list := css.AnimationList{
		Names:     []string{"a", "b"},
		Durations: []time.Duration{time.Second},
	}
	if list.Count() != 2 {
		t.Fatalf("Count() = %d, want 2", list.Count())
	}
	if got := list.At(1).Duration; got != time.Second {
		t.Errorf("At(1).Duration = %v, want the single 1s repeated", got)
	}
}
