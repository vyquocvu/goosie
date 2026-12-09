package layout_test

import (
	"testing"
)

func TestFlexColumnInVerticalWritingModeStacksHorizontally(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; writing-mode: vertical-lr; width: 300px;">
  <div id="a" style="width: 50px; height: 20px;"></div>
  <div id="b" style="width: 50px; height: 20px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.Y, b.Y) {
		t.Errorf("item Y = %v and %v, want equal (column in vertical-lr stacks along the horizontal block axis, one line)", a.Y, b.Y)
	}
	if !almostEqual(b.X, a.X+50) {
		t.Errorf("second item X = %v, want %v (right of the first item)", b.X, a.X+50)
	}
}

func TestFlexRowInVerticalWritingModeStacksVertically(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: row; writing-mode: vertical-rl; height: 300px;">
  <div id="a" style="width: 20px; height: 50px;"></div>
  <div id="b" style="width: 20px; height: 50px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.X, b.X) {
		t.Errorf("item X = %v and %v, want equal (row in vertical-rl stacks along the vertical inline axis, one line)", a.X, b.X)
	}
	if !almostEqual(b.Y, a.Y+50) {
		t.Errorf("second item Y = %v, want %v (below the first item)", b.Y, a.Y+50)
	}
}

func TestFlexColumnInVerticalWritingModeBaselineAlignsCrossAxis(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; writing-mode: vertical-lr; align-items: baseline; border: 3px solid black; font-size: 10px; line-height: 10px;">
  <div id="a" style="padding-left: 30px; margin-left: 10px;">two<br>lines</div>
  <div id="b">hello</div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.Y, b.Y) {
		t.Errorf("item Y = %v and %v, want equal (baselines aligned on the physical cross axis)", a.Y, b.Y)
	}
	if !(b.X > a.X) {
		t.Errorf("second item X = %v, want right of first item X %v (main axis is horizontal)", b.X, a.X)
	}
}
