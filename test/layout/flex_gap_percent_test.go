package layout_test

import "testing"

func TestFlexRowColumnGapPercentUsesContentWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;width:200px;column-gap:10%">
<div id="a" style="width:20px;height:20px"></div>
<div id="b" style="width:20px;height:20px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if off := b.X - (a.X + a.W); !almostEqual(off, 20) {
		t.Errorf("column gap = %v, want 10%% of 200 = 20", off)
	}
}

func TestFlexColumnRowGapPercentUsesContentHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;flex-direction:column;height:200px;row-gap:10%">
<div id="a" style="width:20px;height:20px"></div>
<div id="b" style="width:20px;height:20px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if off := b.Y - (a.Y + a.H); !almostEqual(off, 20) {
		t.Errorf("row gap = %v, want 10%% of 200 = 20", off)
	}
}

func TestFlexColumnRowGapPercentIndefiniteMainIsZero(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;flex-direction:column;flex-wrap:wrap;width:50px;row-gap:50%">
<div id="a" style="width:10px;height:50px"></div>
<div id="b" style="width:10px;height:50px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if b.Y < 0 {
		t.Errorf("second item Y = %v, want non-negative", b.Y)
	}
	if off := b.Y - (a.Y + a.H); !almostEqual(off, 0) {
		t.Errorf("row gap = %v, want 0 for indefinite main size", off)
	}
}

func TestFlexRowWrapLineBreakingWithPercentGap(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;flex-wrap:wrap;width:100px;column-gap:10%">
<div id="a" style="width:60px;height:20px"></div>
<div id="b" style="width:60px;height:20px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if b.X < 0 {
		t.Errorf("second line X = %v, want non-negative", b.X)
	}
	if off := b.Y - (a.Y + a.H); !almostEqual(off, 0) {
		t.Errorf("wrapped line offset = %v, want 0 without row-gap", off)
	}
}

func TestFlexRowJustifyCenterIncludesPercentGap(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;width:200px;column-gap:10%;justify-content:center">
<div id="a" style="width:20px;height:20px"></div>
<div id="b" style="width:20px;height:20px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.X, 70) {
		t.Errorf("first item X = %v, want 70", a.X)
	}
	if off := b.X - (a.X + a.W); !almostEqual(off, 20) {
		t.Errorf("column gap = %v, want 20", off)
	}
}
