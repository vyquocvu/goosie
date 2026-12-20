package layout_test

import (
	"testing"
)

func TestFlexWrapRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; width: 300px; height: 300px;">
  <div style="width: 200px; height: 50px;"></div>
  <div style="width: 200px; height: 50px;"></div>
  <div style="width: 200px; height: 50px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4 (container + 3 items)", len(divs))
	}

	item1, item2, item3 := divs[1], divs[2], divs[3]
	if item2.Y <= item1.Y {
		t.Errorf("item2.Y = %v should be below item1.Y = %v", item2.Y, item1.Y)
	}
	if item3.Y <= item2.Y {
		t.Errorf("item3.Y = %v should be below item2.Y = %v", item3.Y, item2.Y)
	}
	if !almostEqual(item1.X, 0) {
		t.Errorf("item1.X = %v, want 0", item1.X)
	}
	if !almostEqual(item2.X, 0) {
		t.Errorf("item2.X = %v, want 0", item2.X)
	}
	if !almostEqual(item3.X, 0) {
		t.Errorf("item3.X = %v, want 0", item3.X)
	}
}

func TestFlexWrapTwoPerLine(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5 (container + 4 items)", len(divs))
	}

	item1, item2, item3, item4 := divs[1], divs[2], divs[3], divs[4]
	if !almostEqual(item1.Y, item2.Y) {
		t.Errorf("item1.Y = %v and item2.Y = %v should be on the same line", item1.Y, item2.Y)
	}
	if !almostEqual(item3.Y, item4.Y) {
		t.Errorf("item3.Y = %v and item4.Y = %v should be on the same line", item3.Y, item4.Y)
	}
	if item3.Y <= item1.Y {
		t.Errorf("line 2 (Y=%v) should be below line 1 (Y=%v)", item3.Y, item1.Y)
	}
	if !almostEqual(item2.X, 150) {
		t.Errorf("item2.X = %v, want 150", item2.X)
	}
	if !almostEqual(item3.X, 0) {
		t.Errorf("item3.X = %v, want 0 (start of new line)", item3.X)
	}
}

func TestFlexWrapReverseRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap-reverse; width: 300px; height: 300px;">
  <div style="width: 200px; height: 40px;"></div>
  <div style="width: 200px; height: 40px;"></div>
  <div style="width: 200px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}

	item1, item2, item3 := divs[1], divs[2], divs[3]
	if item1.Y <= item2.Y {
		t.Errorf("wrap-reverse: item1.Y = %v should be below item2.Y = %v", item1.Y, item2.Y)
	}
	if item2.Y <= item3.Y {
		t.Errorf("wrap-reverse: item2.Y = %v should be below item3.Y = %v", item2.Y, item3.Y)
	}
}

func TestFlexRowRTLPacksAtRight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; width: 75px; height: 150px; flex-wrap: wrap-reverse; align-content: start; direction: rtl;">
  <div style="width: 50px; height: 50px;"></div>
  <div style="width: 50px; height: 50px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3", len(divs))
	}
	if !almostEqual(divs[1].X, 25) {
		t.Errorf("rtl item1.X = %v, want 25 (main-start at right)", divs[1].X)
	}
	if !almostEqual(divs[2].X, 25) {
		t.Errorf("rtl item2.X = %v, want 25", divs[2].X)
	}
	if divs[1].Y <= divs[2].Y {
		t.Errorf("wrap-reverse rtl: item1.Y = %v should stay below item2.Y = %v (line order is direction independent)", divs[1].Y, divs[2].Y)
	}
}

func TestAlignContentCenterRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: center; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5 (container + 4 items)", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 110) {
		t.Errorf("item1.Y = %v, want 110 (centered)", item1.Y)
	}
	if !almostEqual(item3.Y, 150) {
		t.Errorf("item3.Y = %v, want 150", item3.Y)
	}
}

func TestAlignContentFlexEndRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: flex-end; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 220) {
		t.Errorf("item1.Y = %v, want 220 (flex-end)", item1.Y)
	}
	if !almostEqual(item3.Y, 260) {
		t.Errorf("item3.Y = %v, want 260", item3.Y)
	}
}

func TestAlignContentSpaceBetweenRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: space-between; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 0) {
		t.Errorf("item1.Y = %v, want 0 (space-between first line at start)", item1.Y)
	}
	if !almostEqual(item3.Y, 260) {
		t.Errorf("item3.Y = %v, want 260 (space-between second line)", item3.Y)
	}
}

func TestAlignContentStretchRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 0) {
		t.Errorf("item1.Y = %v, want 0", item1.Y)
	}
	if !almostEqual(item3.Y, 150) {
		t.Errorf("item3.Y = %v, want 150 (stretched line height)", item3.Y)
	}
}

func TestAlignContentStretchAutoHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; width: 300px; height: 300px;">
  <div style="width: 150px;">line one</div>
  <div style="width: 150px;">line two</div>
  <div style="width: 150px;">line three</div>
  <div style="width: 150px;">line four</div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	if !almostEqual(item1.H, 150) {
		t.Errorf("item1.H = %v, want 150 (stretched to line height)", item1.H)
	}
}

func TestFlexWrapColumn(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; width: 400px; height: 200px;">
  <div style="width: 100px; height: 100px;"></div>
  <div style="width: 100px; height: 100px;"></div>
  <div style="width: 100px; height: 100px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4 (container + 3 items)", len(divs))
	}

	item1, item2, item3 := divs[1], divs[2], divs[3]
	if !almostEqual(item1.X, 0) {
		t.Errorf("item1.X = %v, want 0", item1.X)
	}
	if !almostEqual(item2.X, 0) {
		t.Errorf("item2.X = %v, want 0 (same column)", item2.X)
	}
	if item3.X <= item1.X {
		t.Errorf("item3.X = %v, want > %v (wrapped to second column)", item3.X, item1.X)
	}
	if !almostEqual(item3.Y, 0) {
		t.Errorf("item3.Y = %v, want 0 (top of new column)", item3.Y)
	}
}

func TestFlexNoWrap(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: nowrap; width: 200px;">
  <div style="width: 100px; height: 50px; flex-shrink: 0;"></div>
  <div style="width: 100px; height: 50px; flex-shrink: 0;"></div>
  <div style="width: 100px; height: 50px; flex-shrink: 0;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}

	for i := 1; i < len(divs); i++ {
		if !almostEqual(divs[i].Y, 0) {
			t.Errorf("item%d.Y = %v, want 0 (nowrap keeps all on one line)", i, divs[i].Y)
		}
	}
}

func TestAlignContentSpaceAroundRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: space-around; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 55) {
		t.Errorf("item1.Y = %v, want 55 (space-around)", item1.Y)
	}
	if !almostEqual(item3.Y, 205) {
		t.Errorf("item3.Y = %v, want 205 (space-around)", item3.Y)
	}
}

func TestAlignContentSpaceEvenlyRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: space-evenly; width: 300px; height: 300px;">
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
  <div style="width: 150px; height: 40px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}

	item1 := divs[1]
	item3 := divs[3]

	if !almostEqual(item1.Y, 220.0/3.0) {
		t.Errorf("item1.Y = %v, want %.2f (space-evenly)", item1.Y, 220.0/3.0)
	}
	if !almostEqual(item3.Y, 220.0/3.0+40+220.0/3.0) {
		t.Errorf("item3.Y = %v, want %.2f (space-evenly)", item3.Y, 220.0/3.0+40+220.0/3.0)
	}
}

func TestAlignContentStretchColumnNaturalShare(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; width: 200px; height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
  <div style="height: 10px;"><div style="width: 30px; height: 5px;"></div></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	b := divs[2]
	if !almostEqual(b.X, 90) || !almostEqual(b.W, 110) {
		t.Errorf("second line item X=%v W=%v, want 90/110 (natural 30 plus equal share of leftover)", b.X, b.W)
	}
}

func TestAlignContentStretchColumnThreeLines(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; width: 200px; height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
  <div style="height: 10px;"><div style="width: 30px; height: 5px;"></div></div>
  <div style="width: 40px; height: 10px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}
	b, c := divs[2], divs[4]
	if !almostEqual(b.X, 50) || !almostEqual(b.W, 70) {
		t.Errorf("second line item X=%v W=%v, want 50/70", b.X, b.W)
	}
	if !almostEqual(c.X, 120) {
		t.Errorf("third line item X=%v, want 120", c.X)
	}
}

func TestAlignContentFlexStartColumnAutoWidthItem(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; align-content: flex-start; width: 200px; height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
  <div style="height: 10px;"><div style="width: 30px; height: 5px;"></div></div>
  <div style="width: 40px; height: 10px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}
	b, c := divs[2], divs[4]
	if !almostEqual(b.W, 30) {
		t.Errorf("auto-width item W=%v, want 30 (fit-content, not full container width)", b.W)
	}
	if !almostEqual(c.X, 40) {
		t.Errorf("third line item X=%v, want 40", c.X)
	}
}

func TestAlignContentFlexEndColumnSingleLine(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; align-content: flex-end; width: 200px; height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if !almostEqual(divs[1].X, 190) {
		t.Errorf("single line item X=%v, want 190 (align-content applies to a single line)", divs[1].X)
	}
}

func TestAlignContentColumnWrapReverseStretch(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap-reverse; width: 200px; height: 20px;">
  <div style="width: 10px; height: 20px;"></div>
  <div style="height: 20px;"><div style="width: 30px; height: 10px;"></div></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(b.X, 0) || !almostEqual(b.W, 110) {
		t.Errorf("wrap-reverse second line item X=%v W=%v, want 0/110", b.X, b.W)
	}
	if !almostEqual(a.X, 190) {
		t.Errorf("wrap-reverse first line item X=%v, want 190 (cross-start is the right edge)", a.X)
	}
}

func TestAlignContentFlexStartVerticalWritingRow(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; writing-mode: vertical-lr; flex-wrap: wrap; align-content: flex-start; width: 200px; height: 20px;">
  <div style="width: 10px; height: 20px;"></div>
  <div style="height: 20px;"><div style="width: 30px; height: 10px;"></div></div>
  <div style="width: 40px; height: 20px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}
	b, c := divs[2], divs[4]
	if !almostEqual(b.W, 30) {
		t.Errorf("auto-width item W=%v, want 30 (fit-content)", b.W)
	}
	if !almostEqual(c.X, 40) {
		t.Errorf("third line item X=%v, want 40", c.X)
	}
}

func TestAlignContentStretchRowNaturalShare(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; width: 20px; height: 200px;">
  <div style="width: 20px; height: 10px;"></div>
  <div style="width: 20px;"><div style="width: 10px; height: 30px;"></div></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	b := divs[2]
	if !almostEqual(b.Y, 90) || !almostEqual(b.H, 110) {
		t.Errorf("second line item Y=%v H=%v, want 90/110 (natural 30 plus equal share)", b.Y, b.H)
	}
}

func TestAlignContentFlexEndRowSingleLine(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; align-content: flex-end; width: 20px; height: 200px;">
  <div style="width: 20px; height: 10px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if !almostEqual(divs[1].Y, 190) {
		t.Errorf("single line item Y=%v, want 190", divs[1].Y)
	}
}

func TestAlignContentEndColumn(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; align-content: end; width: 200px; height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
  <div style="height: 10px;"><div style="width: 30px; height: 5px;"></div></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	a, b := divs[1], divs[2]
	if !almostEqual(a.X, 160) || !almostEqual(b.X, 170) {
		t.Errorf("align-content end items X=%v/%v, want 160/170 (lines packed at the right)", a.X, b.X)
	}
}

func TestAlignContentEndColumnWrapReverse(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap-reverse; align-content: end; width: 200px; height: 20px;">
  <div style="width: 10px; height: 20px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if !almostEqual(divs[1].X, 190) {
		t.Errorf("wrap-reverse align-content end item X=%v, want 190 (writing-mode end is the right edge)", divs[1].X)
	}
}

func TestAlignContentSpaceBetweenColumnWrapReverseSingleLine(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap-reverse; align-content: space-between; width: 200px; height: 20px;">
  <div style="width: 10px; height: 20px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if !almostEqual(divs[1].X, 190) {
		t.Errorf("single-line space-between item X=%v, want 190 (fallback is flex-start, the right edge in wrap-reverse)", divs[1].X)
	}
}

func TestAlignContentEndRowWrapReverse(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap-reverse; align-content: end; width: 20px; height: 200px;">
  <div style="width: 20px; height: 10px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if !almostEqual(divs[1].Y, 190) {
		t.Errorf("wrap-reverse align-content end item Y=%v, want 190 (writing-mode end is the bottom edge)", divs[1].Y)
	}
}

func TestFlexWrapColumnAutoWidthItemsStretch(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; width: 600px; height: 60px;">
  <div style="height: 20px; margin: 5px;"></div>
  <div style="height: 20px; margin: 5px;"></div>
  <div style="height: 20px; margin: 5px;"></div>
  <div style="height: 20px; margin: 5px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}
	if !almostEqual(divs[1].W, 290) || !almostEqual(divs[3].W, 290) {
		t.Errorf("item widths = %v/%v, want 290/290", divs[1].W, divs[3].W)
	}
	if !almostEqual(divs[3].X, 305) {
		t.Errorf("second line item X=%v, want 305", divs[3].X)
	}
}

func TestFlexRowPercentRowGap(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; gap: 50% 10px; width: 200px; height: 100px;">
  <div style="width: 90px;"></div>
  <div style="width: 90px;"></div>
  <div style="width: 90px;"></div>
  <div style="width: 90px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 5 {
		t.Fatalf("found %d divs, want 5", len(divs))
	}
	if !almostEqual(divs[1].H, 25) || !almostEqual(divs[1].Y, 0) {
		t.Errorf("first line item Y=%v H=%v, want 0/25", divs[1].Y, divs[1].H)
	}
	if !almostEqual(divs[3].Y, 75) || !almostEqual(divs[3].H, 25) {
		t.Errorf("second line item Y=%v H=%v, want 75/25 (50%% row gap)", divs[3].Y, divs[3].H)
	}
}

func TestFlexColumnPercentColumnGap(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; align-content: flex-start; gap: 0px 50%; width: 200px; height: 20px;">
  <div style="width: 10px; height: 20px;"></div>
  <div style="width: 30px; height: 20px;"></div>
  <div style="width: 40px; height: 20px;"></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	if !almostEqual(divs[2].X, 110) || !almostEqual(divs[3].X, 240) {
		t.Errorf("line item X=%v/%v, want 110/240 (50%% column gap)", divs[2].X, divs[3].X)
	}
}

func TestFlexColumnWrapMaxHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; flex-wrap: wrap; width: 200px; max-height: 10px;">
  <div style="width: 10px; height: 10px;"></div>
  <div style="height: 10px;"><div style="width: 30px; height: 5px;"></div></div>
</div>
</body></html>`, 800)
	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	b := divs[2]
	if !almostEqual(b.X, 90) || !almostEqual(b.W, 110) {
		t.Errorf("second line item X=%v W=%v, want 90/110 (max-height forces the wrap)", b.X, b.W)
	}
}

func TestFlexWrapWithGap(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-wrap: wrap; gap: 10px; width: 210px; height: 200px;">
  <div style="width: 100px; height: 50px;"></div>
  <div style="width: 100px; height: 50px;"></div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 3 {
		t.Fatalf("found %d divs, want 3 (container + 2 items)", len(divs))
	}

	item1, item2 := divs[1], divs[2]
	if !almostEqual(item1.Y, item2.Y) {
		t.Errorf("items should be on same line: item1.Y=%v, item2.Y=%v", item1.Y, item2.Y)
	}
	if !almostEqual(item2.X, 110) {
		t.Errorf("item2.X = %v, want 110 (100 + 10px gap)", item2.X)
	}
}
