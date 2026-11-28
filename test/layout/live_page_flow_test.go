package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
)

func maxTextRight(a *layout.Arena, root layout.ObjectID) float32 {
	right := float32(-1)
	var walk func(layout.ObjectID)
	walk = func(id layout.ObjectID) {
		for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			obj := a.Get(kid)
			if obj.Node != nil && obj.Node.Type == dom.NodeText && obj.W > 0 {
				if r := obj.X + obj.W; r > right {
					right = r
				}
			}
			walk(kid)
		}
	}
	walk(root)
	return right
}

func objectID(a *layout.Arena, obj *layout.Object) layout.ObjectID {
	for i := range a.Objects {
		if &a.Objects[i] == obj {
			return layout.ObjectID(i)
		}
	}
	return 0
}

func TestFlexAutoItemIgnoresAbsolutelyPositionedDescendant(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="row" style="display: flex; width: 800px;">
  <div id="title" style="flex: 1 1 auto; font-size: 20px;">Go (programming language)</div>
  <div id="side" style="position: relative;">menu<span style="position: absolute; left: 0; top: 0; display: inline-block; width: 9000px; height: 20px;"></span>
  </div>
</div>
</body></html>`, 800)

	side := findByID(arena, "side")
	title := findByID(arena, "title")
	if side == nil || title == nil {
		t.Fatal("missing flex items")
	}
	if side.W > 200 {
		t.Errorf("side.W = %v, want the in-flow text width: an absolutely positioned child must not feed max-content", side.W)
	}
	if title.W < 300 {
		t.Errorf("title.W = %v, want the title's max-content width, not a min-content squeeze", title.W)
	}
	if title.X+title.W > side.X+1 {
		t.Errorf("title right = %v, want before the side item at %v", title.X+title.W, side.X)
	}
}

func TestFloatInEarlierSiblingSectionIntrudesIntoLaterLines(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<section>
  <div style="float: right; width: 200px; height: 400px;"></div>
  <p style="margin: 0;">lead paragraph beside the information box</p>
</section>
<section>
  <p id="later" style="margin: 0; width: 800px;">later-body paragraph words must wrap before the float that began in the previous section and still reaches down this page</p>
</section>
</body></html>`, 800)

	later := findByID(arena, "later")
	if later == nil {
		t.Fatal("missing later paragraph")
	}
	right := maxTextRight(arena, objectID(arena, later))
	if right < 0 {
		t.Fatal("no text laid out in the later paragraph")
	}
	if right > 600 {
		t.Errorf("later text right edge = %v, want at most 600: the earlier section's float must still narrow this line box", right)
	}
	if later.H < 30 {
		t.Errorf("later.H = %v, want the paragraph wrapped around the float", later.H)
	}
}

func TestGridFixedMaxTrackSharesSpaceWithMinContentSibling(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="grid" style="display: grid; width: 972px; column-gap: 24px; grid-template-columns: minmax(0, 948px) min-content;">
  <div id="main">main column</div>
  <div id="side" style="width: 196px;">side</div>
</div>
</body></html>`, 972)

	main := findByID(arena, "main")
	side := findByID(arena, "side")
	if main == nil || side == nil {
		t.Fatal("missing grid items")
	}
	if !almostEqual(main.W, 752) {
		t.Errorf("main.W = %v, want 752: the 948px growth limit yields to the available room", main.W)
	}
	if !almostEqual(side.X, 776) {
		t.Errorf("side.X = %v, want 776 (752 + 24 gap)", side.X)
	}
	if !almostEqual(side.W, 196) {
		t.Errorf("side.W = %v, want 196", side.W)
	}
}
