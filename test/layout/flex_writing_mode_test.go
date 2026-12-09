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

func TestFlexRowSidewaysRLAlignItemsStartAtRight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; writing-mode: sideways-rl; align-items: start; width: 100px; height: 100px;">
  <div id="a" style="width: 20px; height: 30px;"></div>
</div>
</body></html>`, 800)
	a := findByID(arena, "a")
	if a == nil {
		t.Fatal("missing flex item")
	}
	if !almostEqual(a.X, 80) {
		t.Errorf("item X = %v, want 80 (cross-start of a sideways-rl container is the right edge)", a.X)
	}
}

func TestFlexRowVerticalRLWrapLinesPackAtRight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; writing-mode: vertical-rl; flex-wrap: wrap; align-content: flex-start; width: 200px; height: 20px;">
  <div id="a" style="width: 10px; height: 20px;"></div>
  <div id="b" style="width: 30px; height: 20px;"></div>
  <div id="c" style="width: 40px; height: 20px;"></div>
</div>
</body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	c := findByID(arena, "c")
	if a == nil || b == nil || c == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.X, 190) || !almostEqual(b.X, 160) || !almostEqual(c.X, 120) {
		t.Errorf("item X = %v/%v/%v, want 190/160/120 (lines pack at the right cross-start)", a.X, b.X, c.X)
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
