package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-339
func TestGridContentTrackShrinksBeforeFlexibleSidebarsOverflow(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="grid" style="display:grid; width:1248px; padding:0 16px; grid-template-columns:[left-start] minmax(15rem,1fr) [left-end] 2rem [content-start] minmax(0,48rem) [content-end] 2rem [right-start] minmax(15rem,1fr) [right-end]; grid-template-areas:'left . header . right' 'left . body . right';">
<div id="left" style="grid-area:left; height:100px"></div>
<div id="header" style="grid-area:header; height:50px"></div>
<aside id="right" style="grid-area:right; height:100px"></aside>
<div id="body" style="grid-area:body; height:50px"></div>
</div>
</body></html>`, nil, 1280, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	grid := findByID(session.Arena, "grid")
	left := findByID(session.Arena, "left")
	header := findByID(session.Arena, "header")
	right := findByID(session.Arena, "right")
	if grid == nil || left == nil || header == nil || right == nil {
		t.Fatal("missing grid or grid items")
	}
	if left.W != 240 {
		t.Errorf("left sidebar width = %v, want its 15rem minimum", left.W)
	}
	if header.W != 704 {
		t.Errorf("content track width = %v, want 704 after the 48rem maximum is capped by the free space", header.W)
	}
	if want := header.X + header.W + 32; right.X != want {
		t.Errorf("right sidebar x = %v, want %v after the content track", right.X, want)
	}
	if right.X+right.W > 1280 {
		t.Errorf("grid content overflows the viewport: right edge %v", right.X+right.W)
	}
}
