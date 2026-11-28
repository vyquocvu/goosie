package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-330
func TestWhiteSpaceNowrapKeepsAtomicInlineChildrenOnOneLine(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="nowrap" style="width:200px; white-space:nowrap; font-size:0;"><span id="a" style="display:inline-block; width:80px; height:20px;"></span><span id="b" style="display:inline-block; width:80px; height:20px;"></span><span id="c" style="display:inline-block; width:80px; height:20px;"></span></div>
<div id="normal" style="width:200px; font-size:0;"><span id="d" style="display:inline-block; width:80px; height:20px;"></span><span id="e" style="display:inline-block; width:80px; height:20px;"></span><span id="f" style="display:inline-block; width:80px; height:20px;"></span></div>
<div id="prewrap" style="width:200px; white-space:pre-wrap; font-size:0;"><span id="g" style="display:inline-block; width:80px; height:20px;"></span><span id="h" style="display:inline-block; width:80px; height:20px;"></span><span id="i" style="display:inline-block; width:80px; height:20px;"></span></div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	for _, id := range []string{"nowrap", "normal", "prewrap", "a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		if findByID(session.Arena, id) == nil {
			t.Fatalf("missing layout object %q", id)
		}
	}
	a, b, c := findByID(session.Arena, "a"), findByID(session.Arena, "b"), findByID(session.Arena, "c")
	if a.Y != b.Y || b.Y != c.Y {
		t.Errorf("nowrap children y = %v, %v, %v; want one line", a.Y, b.Y, c.Y)
	}
	if !(a.X < b.X && b.X < c.X) {
		t.Errorf("nowrap children x = %v, %v, %v; want increasing", a.X, b.X, c.X)
	}
	normal := findByID(session.Arena, "normal")
	if normal.H < 40 {
		t.Errorf("normal container height = %v, want two wrapped lines", normal.H)
	}
	d, e, f := findByID(session.Arena, "d"), findByID(session.Arena, "e"), findByID(session.Arena, "f")
	if d.Y != e.Y {
		t.Errorf("normal first line y = %v, %v; want equal", d.Y, e.Y)
	}
	if f.Y <= d.Y {
		t.Errorf("normal third child y = %v, want wrapped below %v", f.Y, d.Y)
	}
	prewrap := findByID(session.Arena, "prewrap")
	if prewrap.H < 40 {
		t.Errorf("pre-wrap container height = %v, want wrapping allowed", prewrap.H)
	}
	g, i := findByID(session.Arena, "g"), findByID(session.Arena, "i")
	if i.Y <= g.Y {
		t.Errorf("pre-wrap third child y = %v, want wrapped below %v", i.Y, g.Y)
	}
}
