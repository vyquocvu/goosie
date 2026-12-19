package layout_test

import (
	"testing"
)

func TestSkeletonPercentagePaddingUsesContainingBlockWidth(t *testing.T) {
	arena := sessionSheets(t, `<!DOCTYPE html><html><head><style>
.row { display:flex; flex-wrap:wrap; width:800px }
.col { flex:0 0 auto; width:25%; padding-right:24px; box-sizing:border-box }
.sk { height:32px; width:100%; padding-bottom:100%; border:1px solid; box-sizing:border-box }
</style></head><body style="margin:0">
<div class="row">
<div class="col"><div class="sk"></div></div>
<div class="col"><div class="sk"></div></div>
<div class="col"><div class="sk"></div></div>
</div>
</body></html>`, 800)

	cols := findAllByTag(arena, "div")
	count := 0
	for _, obj := range cols {
		switch {
		case obj.PaddingRight == 24:
			if !almostEqual(obj.W, 176) {
				t.Errorf("column content W = %v, want 176 (25%% of 800 minus 24 padding)", obj.W)
			}
			if !almostEqual(obj.X, float32(count)*200) {
				t.Errorf("column %d X = %v, want %v", count, obj.X, float32(count)*200)
			}
			count++
		case obj.PaddingBottom > 0:
			if !almostEqual(obj.PaddingBottom, 176) {
				t.Errorf("skeleton padding-bottom = %v, want 176 (100%% of the column content width)", obj.PaddingBottom)
			}
			if !almostEqual(obj.H, 0) {
				t.Errorf("skeleton H = %v, want 0 (border-box height 32 is consumed by padding and border)", obj.H)
			}
		}
	}
	if count != 3 {
		t.Fatalf("columns = %d, want 3", count)
	}
}
