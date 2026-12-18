package layout_test

import (
	"strings"
	"testing"
)

func pctWrapRowHTML() string {
	var b strings.Builder
	b.WriteString(`<html><body style="margin:0"><div id="row" style="display:flex;flex-wrap:wrap;width:768px">`)
	for i := 0; i < 6; i++ {
		b.WriteString(`<div id="i`)
		b.WriteByte(byte('0' + i))
		b.WriteString(`" style="flex:0 0 auto;width:16.6666666667%;padding-right:16px;box-sizing:border-box;height:50px"></div>`)
	}
	b.WriteString(`</div></body></html>`)
	return b.String()
}

func near(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.05
}

func TestFlexWrapPercentItemsStayOnOneLine(t *testing.T) {
	arena := session(t, pctWrapRowHTML(), 800)
	row := findByID(arena, "row")
	if row == nil {
		t.Fatal("row not found")
	}
	if !almostEqual(row.H, 50) {
		t.Errorf("row.H = %v, want 50: six items that exactly fill the line wrapped", row.H)
	}
	for i := 0; i < 6; i++ {
		id := "i" + string(rune('0'+i))
		it := findByID(arena, id)
		if it == nil {
			t.Fatalf("%s not found", id)
		}
		if it.Y != 0 {
			t.Errorf("%s.Y = %v, want 0 (same line)", id, it.Y)
		}
		if want := float32(i) * 128; !near(it.X, want) {
			t.Errorf("%s.X = %v, want %v", id, it.X, want)
		}
	}
}

func TestFlexSpaceBetweenRightmostUsesBorderBox(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div id="row" style="display:flex;justify-content:space-between;width:768px">
<div id="a" style="flex:0 0 auto;width:10%;padding-right:16px;box-sizing:border-box;height:20px"></div>
<div id="b" style="flex:0 0 auto;width:10%;padding-right:16px;box-sizing:border-box;height:20px"></div>
<div id="c" style="flex:0 0 auto;width:10%;padding-right:16px;box-sizing:border-box;height:20px"></div>
</div></body></html>`, 800)
	c := findByID(arena, "c")
	if c == nil {
		t.Fatal("c not found")
	}
	if want := float32(768 - 76.8); !almostEqual(c.X, want) {
		t.Errorf("c.X = %v, want %v: the space-between correction ignored right padding", c.X, want)
	}
	if right := c.X + c.BorderW(); !almostEqual(right, 768) {
		t.Errorf("c right edge = %v, want 768", right)
	}
}

func TestNestedFlexAspectChildKeepsFinalWidthHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div id="outer" style="display:flex;width:800px">
<div id="inner" style="display:flex;flex-wrap:wrap;flex-basis:800px">
<div id="a" style="width:50%"><div style="padding-bottom:100%"></div></div>
<div id="b" style="width:50%"><div style="padding-bottom:100%"></div></div>
</div>
</div></body></html>`, 800)
	a, b := findByID(arena, "a"), findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatalf("a=%v b=%v", a, b)
	}
	if !almostEqual(a.W, 400) {
		t.Errorf("a.W = %v, want 400", a.W)
	}
	if !almostEqual(a.H, 400) {
		t.Errorf("a.H = %v, want 400: a probe-width measurement leaked into the final height", a.H)
	}
	if !almostEqual(b.H, 400) {
		t.Errorf("b.H = %v, want 400", b.H)
	}
}

func TestFlexColumnGrowFillsDefiniteHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div id="col" style="display:flex;flex-direction:column;height:300px">
<div id="grow" style="flex:1"></div>
<div id="fixed" style="height:50px"></div>
</div></body></html>`, 800)
	grow, fixed := findByID(arena, "grow"), findByID(arena, "fixed")
	if grow == nil || fixed == nil {
		t.Fatalf("grow=%v fixed=%v", grow, fixed)
	}
	if !almostEqual(grow.H, 250) {
		t.Errorf("grow.H = %v, want 250 (definite column height still distributes free space)", grow.H)
	}
	if !almostEqual(fixed.Y, 250) {
		t.Errorf("fixed.Y = %v, want 250", fixed.Y)
	}
}

func TestAbsoluteShrinkToFitCentersContentInFinalWidth(t *testing.T) {
	arena := positionedSession(t, `<html><body style="margin:0">
<div style="position:relative;width:768px;height:100px">
<nav id="nav" style="position:absolute;right:8px;top:8px;display:flex;flex-direction:column;align-items:center;row-gap:8px">
<div id="c1" style="height:32px;width:32px"></div>
<div id="c2" style="height:32px;width:32px"></div>
</nav></div></body></html>`, 800)
	nav, c1, c2 := findByID(arena, "nav"), findByID(arena, "c1"), findByID(arena, "c2")
	if nav == nil || c1 == nil || c2 == nil {
		t.Fatalf("nav=%v c1=%v c2=%v", nav, c1, c2)
	}
	if !almostEqual(nav.X, 728) {
		t.Errorf("nav.X = %v, want 728", nav.X)
	}
	if !almostEqual(c1.X, nav.X) {
		t.Errorf("c1.X = %v, want %v: content was centered in the probe width, not the final width", c1.X, nav.X)
	}
	if !almostEqual(c2.Y, 48) {
		t.Errorf("c2.Y = %v, want 48", c2.Y)
	}
}
