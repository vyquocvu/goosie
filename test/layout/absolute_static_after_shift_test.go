package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-336
func TestAbsoluteStaticPositionFollowsAShiftedContainingBlock(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<table id="host" style="width:266px; border-collapse:collapse"><tr><td id="cell">Title<div id="rel" style="position:relative; height:18px"><span>range</span><div id="abs" style="position:absolute; width:10px; height:10px"></div></div></td></tr></table>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	rel := findByID(session.Arena, "rel")
	abs := findByID(session.Arena, "abs")
	if rel == nil || abs == nil {
		t.Fatal("missing relative block or absolute child")
	}
	if rel.Y < 10 {
		t.Fatalf("relative block y = %v, want the blockified inline wrapper below the first line", rel.Y)
	}
	if d := abs.Y - rel.Y; d < -0.5 || d > 0.5 {
		t.Errorf("absolute static y = %v, relative block y = %v; static position moved by %v", abs.Y, rel.Y, d)
	}
}
