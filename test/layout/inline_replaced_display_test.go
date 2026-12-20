package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func TestInlineDisplayedControlKeepsItsReplacedBox(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0;font:16px Arial">
<div><input id="inline" type="search" style="display:inline"></div>
<div><input id="atomic" type="search"></div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	inline := findByID(session.Arena, "inline")
	atomic := findByID(session.Arena, "atomic")
	if inline == nil || atomic == nil {
		t.Fatal("missing inputs")
	}
	if inline.W <= 0 || inline.H <= 0 {
		t.Fatalf("inline search input box = %vx%v, want a nonzero replaced box", inline.W, inline.H)
	}
	if inline.W != atomic.W || inline.H != atomic.H {
		t.Errorf("inline search input box = %vx%v, want the atomic control size %vx%v", inline.W, inline.H, atomic.W, atomic.H)
	}
}

func TestTableCellWidthCountsAReplacedChild(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<table id="t" style="border:1px solid #000"><tr><td id="cell" style="padding:0"><img width="252" height="165" src="data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw=="></td></tr></table>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	cell := findByID(session.Arena, "cell")
	tbl := findByID(session.Arena, "t")
	if cell == nil || tbl == nil {
		t.Fatal("missing table or cell")
	}
	if cell.W < 252 {
		t.Fatalf("cell width = %v, want at least the 252px image", cell.W)
	}
	if tbl.W < 254 {
		t.Errorf("table width = %v, want the border plus the image column", tbl.W)
	}
}
