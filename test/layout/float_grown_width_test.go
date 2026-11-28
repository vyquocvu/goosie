package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-332
func TestRightFloatPositionsByItsUsedWidthWhenContentExceedsDeclaredWidth(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="host" style="width:300px">
<table id="float" style="float:right; width:100px; border-collapse:collapse"><tr><td style="padding:0"><span id="wide" style="display:inline-block; width:240px; height:10px"></span></td></tr></table>
<p id="after">text</p>
</div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	host := findByID(session.Arena, "host")
	fl := findByID(session.Arena, "float")
	if host == nil || fl == nil {
		t.Fatal("missing host or float")
	}
	if fl.W <= 100 {
		t.Fatalf("float width = %v, want the used width grown past the declared 100px", fl.W)
	}
	if right := fl.X + fl.W; right > host.X+host.W+0.5 {
		t.Errorf("float right edge = %v, want at or before host right edge %v", right, host.X+host.W)
	}
}

// qc:BR-332
func TestLeftFloatReservesItsUsedWidthWhenContentExceedsDeclaredWidth(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="host" style="width:300px">
<table id="float" style="float:left; width:100px; border-collapse:collapse"><tr><td style="padding:0"><span id="wide" style="display:inline-block; width:140px; height:10px"></span></td></tr></table><span id="after">text</span>
</div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	host := findByID(session.Arena, "host")
	fl := findByID(session.Arena, "float")
	after := findByID(session.Arena, "after")
	if host == nil || fl == nil || after == nil {
		t.Fatal("missing host, float or following inline")
	}
	if fl.W <= 100 {
		t.Fatalf("float width = %v, want the used width grown past the declared 100px", fl.W)
	}
	if after.X < fl.X+fl.W-0.5 {
		t.Errorf("following inline x = %v, want at or after the float's used right edge %v", after.X, fl.X+fl.W)
	}
}
