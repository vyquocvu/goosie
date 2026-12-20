package engine_test

import (
	"math"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/style"
)

func findNode(t *testing.T, sess *engine.Session, id string) *dom.Node {
	t.Helper()
	var found *dom.Node
	sess.Doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.GetAttribute("id") == id {
			found = n
			return false
		}
		return true
	})
	if found == nil {
		t.Fatalf("node %q not found", id)
	}
	return found
}

func TestTransitionDelayHoldsOldLayoutValue(t *testing.T) {
	sess, _ := newJSSession(t, `<html><head><style>
#t { width: 100px; height: 20px; background-color: rgb(0, 128, 0); transition: background-color 1s linear 100s, width 1s linear 100s; }
#t.on { background-color: rgb(255, 0, 0); width: 200px; }
</style></head><body><div id="t"></div><script>
document.getElementById("t").classList.add("on");
</script></body></html>`)
	node := findNode(t, sess, "t")
	canonical := sess.Styles[node.ID]
	if canonical == nil {
		t.Fatal("canonical style missing")
	}
	if canonical.Width != 200 || canonical.BackgroundColor.R != 255 {
		t.Fatalf("canonical style = width %v bg %+v, want final 200/red", canonical.Width, canonical.BackgroundColor)
	}
	if got := len(sess.Transitions.Active()); got != 2 {
		t.Fatalf("active transitions = %d, want 2", got)
	}
	for _, at := range sess.Transitions.Active() {
		if got := at.Progress(at.StartTime); got != 0 {
			t.Errorf("%s progress during delay = %v, want 0", at.Property, got)
		}
	}
	var laidOut *style.ComputedStyle
	for i := range sess.Arena.Objects {
		obj := &sess.Arena.Objects[i]
		if obj.Node != nil && obj.Node.ID == node.ID {
			laidOut = obj.Style
		}
	}
	if laidOut == nil {
		t.Fatal("laid out style missing")
	}
	if laidOut.Width != 100 {
		t.Errorf("laid out width during delay = %v, want 100", laidOut.Width)
	}
	if laidOut.BackgroundColor.G != 128 || laidOut.BackgroundColor.R != 0 {
		t.Errorf("laid out background during delay = %+v, want green", laidOut.BackgroundColor)
	}
}

func TestTransitionTrackerDelayThenProgress(t *testing.T) {
	tt := engine.NewTransitionTracker()
	start := time.Now()
	tt.Add(&engine.ActiveTransition{
		NodeID:    1,
		Property:  "width",
		StartTime: start,
		Duration:  time.Second,
		Delay:     time.Second,
		Timing:    css.TimingLinear,
		StartNum:  100,
		EndNum:    200,
	})
	at := tt.Active()[0]
	cases := []struct {
		offset time.Duration
		want   float64
	}{
		{500 * time.Millisecond, 0},
		{time.Second, 0},
		{1250 * time.Millisecond, 0.25},
		{1500 * time.Millisecond, 0.5},
		{2 * time.Second, 1},
	}
	for _, tc := range cases {
		if got := at.Progress(start.Add(tc.offset)); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("progress at %v = %v, want %v", tc.offset, got, tc.want)
		}
	}
}

func TestTransitionEndDispatchedOnce(t *testing.T) {
	sess, _ := newJSSession(t, `<html><head><style>
#t { width: 100px; height: 20px; transition: width 1s linear; }
#t.on { width: 200px; }
</style></head><body><div id="t"></div><script>
document.getElementById("t").classList.add("on");
</script></body></html>`)
	node := findNode(t, sess, "t")
	count := 0
	dom.AddEventListener(node, "transitionend", func(*dom.Event) { count++ }, false)
	active := sess.Transitions.Active()
	if len(active) != 1 {
		t.Fatalf("active transitions = %d, want 1", len(active))
	}
	active[0].StartTime = time.Now().Add(-2 * time.Second)
	active[0].Delay = 0

	sess.PumpJS(800)
	if count != 1 {
		t.Fatalf("transitionend count = %d after completion, want 1", count)
	}
	sess.PumpJS(800)
	if count != 1 {
		t.Fatalf("transitionend count = %d after second pump, want 1", count)
	}
}

func arenaStyle(sess *engine.Session, id dom.NodeID) *style.ComputedStyle {
	for i := range sess.Arena.Objects {
		if sess.Arena.Objects[i].Node != nil && sess.Arena.Objects[i].Node.ID == id {
			return sess.Arena.Objects[i].Style
		}
	}
	return nil
}

func TestTransitionCompletionRestoresBaseStyleInArena(t *testing.T) {
	sess, _ := newJSSession(t, `<html><head><style>
#t { width: 100px; height: 20px; background-color: rgb(0, 68, 170); transition: background-color 1s linear; }
</style></head><body><div id="t"></div></body></html>`)
	node := findNode(t, sess, "t")
	base := sess.Styles[node.ID]
	if base == nil {
		t.Fatal("base style missing")
	}
	at := &engine.ActiveTransition{
		NodeID:     node.ID,
		Property:   "background-color",
		StartTime:  time.Now(),
		Duration:   time.Second,
		Timing:     css.TimingLinear,
		StartColor: css.Color{R: 255},
		EndColor:   css.Color{G: 255},
		IsColor:    true,
	}
	sess.Transitions.Add(at)

	if err := sess.Reflow(800); err != nil {
		t.Fatal(err)
	}
	laidOut := arenaStyle(sess, node.ID)
	if laidOut == nil {
		t.Fatal("laid out style missing while the transition is in flight")
	}
	if laidOut.BackgroundColor.R != 255 || laidOut.BackgroundColor.B != 0 {
		t.Fatalf("arena background in flight = %+v, want the transition's start color", laidOut.BackgroundColor)
	}

	at.StartTime = time.Now().Add(-2 * time.Second)
	if !sess.PumpJS(800) {
		t.Fatal("PumpJS returned false on the transition's completion tick")
	}
	laidOut = arenaStyle(sess, node.ID)
	if laidOut == nil {
		t.Fatal("laid out style missing after completion")
	}
	if laidOut.BackgroundColor != base.BackgroundColor {
		t.Fatalf("arena background after completion = %+v, want base %+v",
			laidOut.BackgroundColor, base.BackgroundColor)
	}
}

func TestStepsTimingEval(t *testing.T) {
	cases := []struct {
		spec string
		t    float64
		want float64
	}{
		{"steps(4, end)", 0, 0},
		{"steps(4, end)", 0.25, 0.25},
		{"steps(4, end)", 0.49, 0.25},
		{"steps(4, end)", 0.5, 0.5},
		{"steps(4, end)", 0.75, 0.75},
		{"steps(4, end)", 1, 1},
		{"steps(2, start)", 0, 0.5},
		{"steps(2, start)", 0.25, 0.5},
		{"steps(2, start)", 0.5, 1},
		{"steps(2, start)", 1, 1},
		{"steps(2, jump-none)", 0, 0},
		{"steps(2, jump-none)", 0.25, 0},
		{"steps(2, jump-none)", 0.49, 0},
		{"steps(2, jump-none)", 0.5, 1},
		{"steps(2, jump-none)", 0.75, 1},
		{"steps(2, jump-none)", 1, 1},
		{"steps(2, jump-both)", 0, 1.0 / 3},
		{"steps(2, jump-both)", 0.25, 1.0 / 3},
		{"steps(2, jump-both)", 0.5, 2.0 / 3},
		{"steps(2, jump-both)", 1, 1},
	}
	for _, tc := range cases {
		got := css.ParseTimingFunc(tc.spec).Eval(tc.t)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s.Eval(%v) = %v, want %v", tc.spec, tc.t, got, tc.want)
		}
	}
}

func TestStepsDefaultIsEnd(t *testing.T) {
	if css.ParseTimingFunc("steps(3)") != css.ParseTimingFunc("steps(3, end)") {
		t.Error("steps(3) and steps(3, end) parsed differently")
	}
	if css.ParseTimingFunc("steps(3)") != css.ParseTimingFunc("steps(3, jump-end)") {
		t.Error("steps(3) and steps(3, jump-end) parsed differently")
	}
}

func TestCubicBezierTimingEval(t *testing.T) {
	linear := css.ParseTimingFunc("cubic-bezier(0, 0, 1, 1)")
	for _, v := range []float64{0.1, 0.25, 0.5, 0.75, 0.9} {
		if got := linear.Eval(v); math.Abs(got-v) > 1e-6 {
			t.Errorf("cubic-bezier(0,0,1,1).Eval(%v) = %v, want %v", v, got, v)
		}
	}
	symmetric := css.ParseTimingFunc("cubic-bezier(0.42, 0, 0.58, 1)")
	if got := symmetric.Eval(0.5); math.Abs(got-0.5) > 1e-6 {
		t.Errorf("symmetric cubic-bezier at 0.5 = %v, want 0.5", got)
	}
	if a, b := symmetric.Eval(0.25), symmetric.Eval(0.75); math.Abs(a+b-1) > 1e-6 {
		t.Errorf("symmetric cubic-bezier eval(0.25)+eval(0.75) = %v, want 1", a+b)
	}
	ease := css.ParseTimingFunc("ease")
	if got := ease.Eval(0.5); math.Abs(got-0.8024) > 1e-3 {
		t.Errorf("ease.Eval(0.5) = %v, want ~0.8024", got)
	}
}
