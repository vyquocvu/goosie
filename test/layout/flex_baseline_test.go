package layout_test

import (
	"testing"
)

func TestFlexRowBaselineAlignsEmptyItemsByBottomEdge(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; align-items:baseline; width:200px; height:100px">
  <div style="width:10px; height:10px"></div>
  <div style="width:10px; height:30px"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(a.Y, 20) {
		t.Errorf("small item Y = %v, want 20 so its bottom edge meets the tall item's", a.Y)
	}
	if !almostEqual(b.Y, 0) {
		t.Errorf("tall item Y = %v, want 0", b.Y)
	}
	if !almostEqual(a.Y+a.H, b.Y+b.H) {
		t.Errorf("bottoms = %v and %v, want them equal", a.Y+a.H, b.Y+b.H)
	}
}

func TestFlexRowBaselineWrapReversePacksFromCrossEnd(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-wrap:wrap-reverse; align-items:baseline; width:200px; height:50px">
  <div style="width:10px; height:10px"></div>
  <div style="width:10px; height:30px"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(a.Y, 40) {
		t.Errorf("small item Y = %v, want 40", a.Y)
	}
	if !almostEqual(b.Y, 20) {
		t.Errorf("tall item Y = %v, want 20", b.Y)
	}
	if !almostEqual(a.Y+a.H, 50) || !almostEqual(b.Y+b.H, 50) {
		t.Errorf("bottoms = %v and %v, want both at the cross-start edge 50", a.Y+a.H, b.Y+b.H)
	}
}

func TestFlexRowBaselineAlignsTextBaselines(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; align-items:baseline; width:200px; height:100px">
  <div style="font-size:10px; line-height:1">A</div>
  <div style="font-size:40px; line-height:1">B</div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(b.Y, 0) {
		t.Errorf("tall-text item Y = %v, want 0 (largest ascent sits at cross-start)", b.Y)
	}
	if !(a.Y > 0) {
		t.Errorf("small-text item Y = %v, want it pushed down to meet the taller baseline", a.Y)
	}
}

func TestFlexRowBaselineSameFontKeepsItemsFlush(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; align-items:baseline; width:200px; height:100px">
  <div style="font-size:20px; line-height:1">A</div>
  <div style="font-size:20px; line-height:1">B</div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	if !almostEqual(divs[1].Y, divs[2].Y) {
		t.Errorf("Y = %v and %v, want equal for equal fonts", divs[1].Y, divs[2].Y)
	}
}

func TestFlexRowLastBaselineAlignsLastLines(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; align-items:last baseline; width:200px; height:100px">
  <div style="font-size:20px; line-height:1">A<br>A</div>
  <div style="font-size:20px; line-height:1">B</div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(a.Y+a.H, b.Y+b.H) {
		t.Errorf("last baselines = %v and %v, want them equal", a.Y+a.H, b.Y+b.H)
	}
	if !(a.Y < b.Y) {
		t.Errorf("two-line item Y = %v must sit above one-line item Y = %v when last baselines align", a.Y, b.Y)
	}
}

func TestFlexColumnBaselineAlignsVerticalItems(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; align-items:baseline; width:200px; border:3px solid black; font-size:10px; line-height:10px">
  <div style="writing-mode:vertical-lr; padding-left:30px; margin-left:10px">two<br>lines</div>
  <div style="writing-mode:vertical-lr">hello</div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	if !almostEqual(divs[1].X, 13) {
		t.Errorf("vertical-lr padded item X = %v, want 13", divs[1].X)
	}
	if !almostEqual(divs[2].X, divs[1].X+30) {
		t.Errorf("second vertical-lr item X = %v, want %v so first baselines align", divs[2].X, divs[1].X+30)
	}
}

func TestFlexColumnBaselineSynthesizesEmptyVerticalItem(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; writing-mode:vertical-rl; align-items:baseline; border:3px solid black">
  <div style="writing-mode:horizontal-tb; font-size:30px; line-height:30px">line1<br>line2</div>
  <div style="writing-mode:horizontal-tb; font-size:20px; line-height:20px">line1<br>line2</div>
  <div style="font-size:16px; line-height:16px; width:40px; height:40px"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	if !almostEqual(divs[1].Y, 3) {
		t.Errorf("large text item Y = %v, want 3", divs[1].Y)
	}
	if !almostEqual(divs[2].Y, 11) {
		t.Errorf("small text item Y = %v, want 11", divs[2].Y)
	}
	if !almostEqual(divs[3].Y, 7) {
		t.Errorf("empty vertical item Y = %v, want 7 from its synthesized middle baseline", divs[3].Y)
	}
}

func TestFlexColumnBaselineSynthesizesEmptyHorizontalItem(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; align-items:baseline; width:200px; border:3px solid black">
  <div id="rl1" style="writing-mode:vertical-rl; font-size:30px; line-height:1; margin:5px 7px 9px 11px">line1<br>line2</div>
  <div id="rl2" style="writing-mode:vertical-rl; font-size:20px; line-height:1; margin:5px 7px 9px 11px">line1<br>line2</div>
  <div id="empty" style="writing-mode:horizontal-tb; width:40px; height:40px; margin:5px 7px 9px 11px"></div>
  <div id="lr1" style="writing-mode:vertical-lr; font-size:30px; line-height:1; margin:5px 7px 9px 11px">line1<br>line2</div>
  <div id="lr2" style="writing-mode:vertical-lr; font-size:20px; line-height:1; margin:5px 7px 9px 11px">line1<br>line2</div>
</div>
</body></html>`, 800)
	empty := findByID(arena, "empty")
	lr1 := findByID(arena, "lr1")
	if empty == nil || lr1 == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(lr1.X, 14) {
		t.Errorf("vertical-lr item X = %v, want 14", lr1.X)
	}
	if !almostEqual(empty.X, lr1.X+15) {
		t.Errorf("empty horizontal item X = %v, want %v (its start edge on the vertical-lr baseline line)", empty.X, lr1.X+15)
	}
}

func TestFlexColumnBaselineAlignsInlineStart(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; align-items:baseline; width:50px; height:50px">
  <div style="width:30px; height:10px; margin-right:5px"></div>
  <div style="width:10px; height:10px"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	if !almostEqual(divs[1].X, divs[2].X) {
		t.Errorf("X = %v and %v, want both at the same inline-axis baseline", divs[1].X, divs[2].X)
	}

	rtl := session(t, `<html><body style="margin:0; direction:rtl">
<div style="display:flex; flex-direction:column; align-items:baseline; width:50px; height:50px">
  <div style="width:30px; height:10px; margin-right:5px"></div>
  <div style="width:10px; height:10px"></div>
</div>
</body></html>`, 800)
	rdivs := findAllByTag(rtl, "div")
	if len(rdivs) != 3 {
		t.Fatalf("found %d divs, want 3", len(rdivs))
	}
	if !almostEqual(rdivs[1].X, 15) {
		t.Errorf("rtl wide item X = %v, want 15 (cross-start is the right edge)", rdivs[1].X)
	}
	if !almostEqual(rdivs[1].X, rdivs[2].X) {
		t.Errorf("rtl X = %v and %v, want both at the same inline-axis baseline", rdivs[1].X, rdivs[2].X)
	}
}
