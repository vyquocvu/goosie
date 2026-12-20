package engine_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/engine"
)

func TestPaintOnlyFastPathDoesNotStrandLayoutAnimation(t *testing.T) {
	sess, _ := newJSSession(t, `<html><head><style>
#t { width: 100px; height: 20px; background-color: rgb(0, 0, 0); }
</style></head><body><div id="t"></div></body></html>`)
	node := findNode(t, sess, "t")
	start := time.Now().Add(-500 * time.Millisecond)
	sess.Transitions.Add(&engine.ActiveTransition{
		NodeID:    node.ID,
		Property:  "width",
		StartTime: start,
		Duration:  time.Second,
		Timing:    css.TimingLinear,
		StartNum:  100,
		EndNum:    300,
	})
	sess.Transitions.Add(&engine.ActiveTransition{
		NodeID:    node.ID,
		Property:  "opacity",
		StartTime: start,
		Duration:  time.Second,
		Timing:    css.TimingLinear,
		StartNum:  0.2,
		EndNum:    0.8,
	})
	if err := sess.Reflow(800); err != nil {
		t.Fatal(err)
	}
	laidOut := arenaStyle(sess, node.ID)
	if laidOut == nil {
		t.Fatal("arena style missing while both transitions are in flight")
	}
	if laidOut.Width <= 150 {
		t.Fatalf("arena width in flight = %v, want the interpolated width above the base", laidOut.Width)
	}
	builds := sess.WorkCounts().LayoutBuilds
	sess.Transitions.Cancel(node.ID, "width")
	sess.PumpJS(800)
	if got := sess.WorkCounts().LayoutBuilds; got == builds {
		t.Fatalf("layout builds = %d after the width transition was cancelled, want the reflow that unwinds it", got)
	}
}
