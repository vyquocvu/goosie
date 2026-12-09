package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestVerticalBlockChildrenStackRightToLeft(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; width: 300px; height: 200px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
<div id="c" style="width: 70px; height: 20px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	c := findByID(arena, "c")
	if a == nil || b == nil || c == nil {
		t.Fatal("missing block children")
	}
	if !almostEqual(a.X+a.W, 300) {
		t.Errorf("a right edge = %v, want 300 (first at block-start right)", a.X+a.W)
	}
	if !almostEqual(b.X+b.W, 250) {
		t.Errorf("b right edge = %v, want 250 (stacked left of a by a block size)", b.X+b.W)
	}
	if !almostEqual(c.X+c.W, 190) {
		t.Errorf("c right edge = %v, want 190 (stacked left of b by b block size)", c.X+c.W)
	}
	if !almostEqual(a.Y, 0) || !almostEqual(b.Y, 0) || !almostEqual(c.Y, 0) {
		t.Errorf("child Y positions = %v, %v, %v, want all at inline start 0", a.Y, b.Y, c.Y)
	}
}

func TestVerticalLRBlockChildrenStackLeftToRight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-lr; width: 300px; height: 200px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
<div id="c" style="width: 70px; height: 20px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	c := findByID(arena, "c")
	if a == nil || b == nil || c == nil {
		t.Fatal("missing block children")
	}
	if !almostEqual(a.X, 0) {
		t.Errorf("a X = %v, want 0 (block-start left)", a.X)
	}
	if !almostEqual(b.X, 50) {
		t.Errorf("b X = %v, want 50", b.X)
	}
	if !almostEqual(c.X, 110) {
		t.Errorf("c X = %v, want 110", c.X)
	}
}

func TestSidewaysRLBlockChildrenStackRightToLeft(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: sideways-rl; width: 300px; height: 200px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing block children")
	}
	if !almostEqual(a.X+a.W, 300) {
		t.Errorf("a right edge = %v, want 300", a.X+a.W)
	}
	if !almostEqual(b.X+b.W, 250) {
		t.Errorf("b right edge = %v, want 250", b.X+b.W)
	}
}

func TestVerticalBlockMarginCollapseAlongHorizontalAxis(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; width: 300px; height: 200px; padding-right: 5px;">
<div id="a" style="width: 50px; height: 40px; margin-right: 10px; margin-left: 20px;"></div>
<div id="b" style="width: 60px; height: 30px; margin-right: 30px;"></div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing block children")
	}
	if !almostEqual(a.X+a.W, 290) {
		t.Errorf("a right edge = %v, want 290 (block-start margin 10 inside content edge)", a.X+a.W)
	}
	if !almostEqual(b.X+b.W, 210) {
		t.Errorf("b right edge = %v, want 210 (collapsed gap max(20, 30) left of a)", b.X+b.W)
	}
}

func TestVerticalBlockOrthogonalChildKeepsInternalLayout(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; width: 300px; height: 200px;">
<div id="orth" style="writing-mode: horizontal-tb; width: 80px; height: 50px;">
<div id="g1" style="width: 30px; height: 10px;"></div>
<div id="g2" style="width: 20px; height: 15px;"></div>
</div>
<div id="next" style="width: 40px; height: 20px;"></div>
</div>
</body></html>`, 800)

	orth := findByID(arena, "orth")
	g1 := findByID(arena, "g1")
	g2 := findByID(arena, "g2")
	next := findByID(arena, "next")
	if orth == nil || g1 == nil || g2 == nil || next == nil {
		t.Fatal("missing orthogonal subtree")
	}
	if !almostEqual(orth.X+orth.W, 300) || !almostEqual(orth.Y, 0) {
		t.Errorf("orth X/W/Y = %v/%v/%v, want right edge 300 at top", orth.X, orth.W, orth.Y)
	}
	if !almostEqual(g1.X, orth.X) || !almostEqual(g1.Y, 0) {
		t.Errorf("g1 at %v,%v, want orth content top-left %v,0", g1.X, g1.Y, orth.X)
	}
	if !almostEqual(g2.X, orth.X) || !almostEqual(g2.Y, 10) {
		t.Errorf("g2 at %v,%v, want stacked below g1 inside horizontal child at %v,10", g2.X, g2.Y, orth.X)
	}
	if !almostEqual(next.X+next.W, 220) {
		t.Errorf("next right edge = %v, want 220 (left of orth block size 80)", next.X+next.W)
	}
}

func TestVerticalBlockAutoWidthIsSumOfChildren(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-lr; height: 100px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
<div id="c" style="width: 70px; height: 20px;"></div>
</div>
</body></html>`, 800)

	v := findByID(arena, "v")
	if v == nil {
		t.Fatal("missing vertical container")
	}
	if !almostEqual(v.W, 180) {
		t.Errorf("vertical container auto W = %v, want 180 (sum of block children)", v.W)
	}
	if !almostEqual(v.H, 100) {
		t.Errorf("vertical container H = %v, want definite 100", v.H)
	}
}

func TestVerticalBlockAutoWidthRightAnchored(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; height: 100px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
</div>
</body></html>`, 800)

	v := findByID(arena, "v")
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if v == nil || a == nil || b == nil {
		t.Fatal("missing vertical container or children")
	}
	if !almostEqual(v.W, 110) {
		t.Errorf("vertical-rl container auto W = %v, want 110", v.W)
	}
	if !almostEqual(a.X+a.W, v.X+v.W) {
		t.Errorf("a right edge = %v, want container right edge %v after shrink", a.X+a.W, v.X+v.W)
	}
	if !almostEqual(b.X+b.W, a.X) {
		t.Errorf("b right edge = %v, want a left edge %v", b.X+b.W, a.X)
	}
}

func TestVerticalBlockAutoHeightIsMaxChildExtent(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-lr; width: 300px;">
<div id="a" style="width: 50px; height: 40px;"></div>
<div id="b" style="width: 60px; height: 30px;"></div>
</div>
</body></html>`, 800)

	v := findByID(arena, "v")
	if v == nil {
		t.Fatal("missing vertical container")
	}
	if !almostEqual(v.H, 40) {
		t.Errorf("vertical container auto H = %v, want 40 (max child inline extent)", v.H)
	}
}

func TestVerticalBlockDirectTextAnonymousBlockStacksHorizontally(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; width: 300px; height: 100px; font-size: 10px; line-height: 10px;">aaaa<br>bbbb<div id="b" style="width: 50px; height: 10px;"></div></div>
</body></html>`, 800)
	layout.Inline(arena, layout.ObjectID(1))

	b := findByID(arena, "b")
	if b == nil {
		t.Fatal("missing block child after direct text")
	}
	if !almostEqual(b.X+b.W, 280) {
		t.Errorf("b right edge = %v, want 280 (left of anonymous text block of two 10px lines)", b.X+b.W)
	}
}
