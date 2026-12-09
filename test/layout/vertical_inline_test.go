package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestVerticalInlineBlockSizeIsLinesTimesLineHeight(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-rl; height: 200px; font-size: 10px; line-height: 10px;">aaaa bbbb<br>cccc</div>
</body></html>`, 800)
	layout.Inline(arena, layout.ObjectID(1))

	v := findByID(arena, "v")
	if v == nil {
		t.Fatal("missing vertical container")
	}
	if !almostEqual(v.W, 20) {
		t.Errorf("vertical container W = %v, want 20 (two lines at 10px line-height)", v.W)
	}
	if !almostEqual(v.H, 200) {
		t.Errorf("vertical container H = %v, want 200 (definite inline size)", v.H)
	}
}

func TestVerticalInlineLineBoxesStackHorizontally(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-lr; height: 100px; width: 300px; font-size: 10px; line-height: 10px;">aaaa<br>bbbb</div>
</body></html>`, 800)
	layout.Inline(arena, layout.ObjectID(1))

	first := findWordObject(arena, "aaaa")
	second := findWordObject(arena, "bbbb")
	if first == nil || second == nil {
		t.Fatal("word objects not found")
	}
	if !almostEqual(first.Y, second.Y) {
		t.Errorf("first word Y = %v, second word Y = %v, want equal (both at inline start)", first.Y, second.Y)
	}
	if !almostEqual(second.X, first.X+10) {
		t.Errorf("second word X = %v, want %v (second line right of first in vertical-lr)", second.X, first.X+10)
	}
}

func TestVerticalInlineWrapsAtInlineSize(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: vertical-lr; height: 25px; font-size: 10px; line-height: 10px;">aaaa bbbb cccc dddd</div>
</body></html>`, 800)
	layout.Inline(arena, layout.ObjectID(1))

	v := findByID(arena, "v")
	if v == nil {
		t.Fatal("missing vertical container")
	}
	if !almostEqual(v.W, 40) {
		t.Errorf("vertical container W = %v, want 40 (four wrapped lines at 10px line-height)", v.W)
	}
}

func TestSidewaysInlineBlockSize(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div id="v" style="writing-mode: sideways-rl; height: 200px; font-size: 10px; line-height: 10px;">aaaa<br>bbbb</div>
</body></html>`, 800)
	layout.Inline(arena, layout.ObjectID(1))

	v := findByID(arena, "v")
	if v == nil {
		t.Fatal("missing sideways container")
	}
	if !almostEqual(v.W, 20) {
		t.Errorf("sideways container W = %v, want 20 (two lines at 10px line-height)", v.W)
	}
	first := findWordObject(arena, "aaaa")
	second := findWordObject(arena, "bbbb")
	if first == nil || second == nil {
		t.Fatal("word objects not found")
	}
	if !(second.X < first.X) {
		t.Errorf("second word X = %v, want left of first word X %v (block direction right-to-left)", second.X, first.X)
	}
}

func TestVerticalFlexItemBlockSizeInColumnFlex(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; width: 200px; align-items: baseline; font-size: 10px; line-height: 10px;">
<div id="a" style="writing-mode: vertical-rl;">two<br>lines</div>
<div id="b" style="writing-mode: vertical-rl;">hello</div>
</div>
</body></html>`, 800)

	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if !almostEqual(a.W, 20) {
		t.Errorf("flex item a W = %v, want 20 (block-size of two lines, not container width)", a.W)
	}
	if !almostEqual(b.W, 10) {
		t.Errorf("flex item b W = %v, want 10 (block-size of one line, not container width)", b.W)
	}
	if !(a.X > 100 && b.X > a.X) {
		t.Errorf("flex item X positions = %v, %v, want baseline-aligned toward the right edge", a.X, b.X)
	}
}
