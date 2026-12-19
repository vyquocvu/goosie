package layout_test

import (
	"testing"
)

func TestFlexRowMaxContentUsesReplacedIntrinsicWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div id="row" style="display:flex; width:1000px">
<div id="fixed" style="width:200px"></div>
<div id="search" style="display:flex; flex:1 1 auto; min-width:0">
<input id="field" style="flex:1 1 auto; min-width:0">
</div>
<div id="tail" style="width:100px"></div>
</div>
</body></html>`, 1000)

	search := findByID(arena, "search")
	tail := findByID(arena, "tail")
	if search == nil || tail == nil {
		t.Fatal("missing layout objects")
	}
	searchW := search.W + search.PaddingLeft + search.PaddingRight + search.BorderLeft + search.BorderRight
	if !almostEqual(searchW, 700) {
		t.Errorf("search border width = %v, want 700 (flex resolves from the input's intrinsic width)", searchW)
	}
	if !almostEqual(tail.X, 900) {
		t.Errorf("tail X = %v, want 900 (no intrinsic measurement blowup)", tail.X)
	}
}

func TestFlexRowAutomaticMinimumOfInputIsIntrinsic(t *testing.T) {
	plain := session(t, `<html><body style="margin:0"><input id="field"></body></html>`, 800)
	plainField := findByID(plain, "field")
	if plainField == nil {
		t.Fatal("missing plain input")
	}
	intrinsic := plainField.W + plainField.PaddingLeft + plainField.PaddingRight + plainField.BorderLeft + plainField.BorderRight

	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; width:100px">
<input id="field" style="flex:1 1 auto">
<div style="width:50px"></div>
</div>
</body></html>`, 100)
	field := findByID(arena, "field")
	if field == nil {
		t.Fatal("missing flex input")
	}
	border := field.W + field.PaddingLeft + field.PaddingRight + field.BorderLeft + field.BorderRight
	if !almostEqual(border, intrinsic) {
		t.Errorf("flex input border width = %v, want intrinsic %v (automatic minimum is the input's own size)", border, intrinsic)
	}
}

func TestFlexItemMinWidthZeroOverridesAutomaticMinimum(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; width:100px">
<input id="field" style="flex:1 1 auto; min-width:0; padding:0; border:0">
<div style="width:50px; flex-shrink:0"></div>
</div>
</body></html>`, 100)
	field := findByID(arena, "field")
	if field == nil {
		t.Fatal("missing input")
	}
	border := field.W + field.PaddingLeft + field.PaddingRight + field.BorderLeft + field.BorderRight
	if !almostEqual(border, 50) {
		t.Errorf("input border width = %v, want 50 (min-width:0 allows shrinking below intrinsic)", border)
	}
}

func TestColumnFlexStretchesMeasuredItemToLineWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; width:80px">
<div id="item" style="display:flex; padding:0 10px">ab</div>
</div>
</body></html>`, 800)
	item := findByID(arena, "item")
	if item == nil {
		t.Fatal("missing item")
	}
	border := item.W + item.PaddingLeft + item.PaddingRight
	if !almostEqual(border, 80) {
		t.Errorf("item border width = %v, want 80 (stretch applies after shrink-to-fit measurement)", border)
	}
}

func TestIntrinsicControlHonoursMinWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="width:64px">
<button id="btn" style="display:flex; box-sizing:border-box; min-width:64px; padding:12px 2px 12px 8px; border:0">cart</button>
</div>
</body></html>`, 800)
	btn := findByID(arena, "btn")
	if btn == nil {
		t.Fatal("missing button")
	}
	border := btn.W + btn.PaddingLeft + btn.PaddingRight
	if !almostEqual(border, 64) {
		t.Errorf("button border width = %v, want 64 (min-width clamps intrinsic control)", border)
	}
}
