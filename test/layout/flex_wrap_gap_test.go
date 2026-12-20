package layout_test

import "testing"

func TestFlexWrapLineSpacingUsesRowGap(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex;flex-wrap:wrap;width:100px;gap:16px 32px">
<div id="a" style="width:60px;height:20px"></div>
<div id="b" style="width:60px;height:20px"></div>
</div></body></html>`, 800)
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("missing flex items")
	}
	if off := b.Y - (a.Y + a.H); !almostEqual(off, 16) {
		t.Errorf("wrapped line offset = %v, want row-gap 16 (column-gap is 32)", off)
	}
}
