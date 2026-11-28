package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-331
func TestTableCellInlineContentAdvancesBeforeFollowingBlock(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<table style="width:300px; border-collapse:collapse"><tr>
<td id="cell" style="padding:0; vertical-align:top">Domestic goat<br><div id="after" style="height:20px">Temporal range</div></td>
</tr></table>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	cell := findByID(session.Arena, "cell")
	after := findByID(session.Arena, "after")
	if cell == nil || after == nil {
		t.Fatal("missing table cell or following block")
	}
	if after.Y < cell.Y+16 {
		t.Errorf("following block y = %v, want below the inline line starting at cell y %v", after.Y, cell.Y)
	}
	if after.Y+after.H > cell.Y+cell.H+0.5 {
		t.Errorf("cell height %v does not contain the following block ending at %v", cell.H, after.Y+after.H-cell.Y)
	}
}

// qc:BR-331
func TestTableCellInlineOnlyContentKeepsSingleFlow(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<table style="width:300px; border-collapse:collapse"><tr>
<td id="cell" style="padding:0; vertical-align:top"><span id="first">one</span> <span id="second">two</span></td>
</tr></table>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	first := findByID(session.Arena, "first")
	second := findByID(session.Arena, "second")
	if first == nil || second == nil {
		t.Fatal("missing inline spans")
	}
	if first.Y != second.Y {
		t.Errorf("inline spans y = %v and %v, want one line", first.Y, second.Y)
	}
	if second.X <= first.X {
		t.Errorf("inline spans x = %v and %v, want left-to-right order", first.X, second.X)
	}
}

// qc:BR-331
func TestInlineWrapperWithBlockChildAdvancesTheFlow(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="host" style="width:300px">before<span id="mid"><div id="inner" style="height:30px">inner</div></span>after</div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	host := findByID(session.Arena, "host")
	inner := findByID(session.Arena, "inner")
	if host == nil || inner == nil {
		t.Fatal("missing host or inner block")
	}
	if inner.Y < host.Y+10 {
		t.Errorf("inner block y = %v, want below the first inline line starting at %v", inner.Y, host.Y)
	}
	if host.H < inner.Y-host.Y+30 {
		t.Errorf("host height = %v, does not contain the block ending at %v", host.H, inner.Y-host.Y+30)
	}
}
