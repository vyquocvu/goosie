package layout_test

import (
	"testing"
)

func TestFlexAutomaticMinimumSizeKeepsReplacedItems(t *testing.T) {
	arena := sessionH(t, `<html><body style="margin:0"><div style="display:flex;width:120px">
<a id="logo" style="display:flex;width:52px;padding:8px;box-sizing:border-box"><img style="width:36px;max-width:100%"></a>
<div id="search" style="flex:1 1 auto"><input style="width:500px"></div>
</div></body></html>`, 800, 600)

	logo := findByID(arena, "logo")
	if logo == nil {
		t.Fatal("logo not found")
	}
	borderW := logo.W + logo.PaddingLeft + logo.PaddingRight + logo.BorderLeft + logo.BorderRight
	if !almostEqual(borderW, 52) {
		t.Errorf("logo border width = %v, want 52 (automatic minimum size is the replaced content)", borderW)
	}
	search := findByID(arena, "search")
	if search == nil {
		t.Fatal("search not found")
	}
	if !almostEqual(search.X, 52) {
		t.Errorf("search X = %v, want 52", search.X)
	}
	inputs := findAllByTag(arena, "input")
	if len(inputs) != 1 {
		t.Fatalf("inputs = %d, want 1", len(inputs))
	}
	if !almostEqual(inputs[0].W, 500) {
		t.Errorf("input W = %v, want 500", inputs[0].W)
	}
}
