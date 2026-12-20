package layout_test

import (
	"strings"
	"testing"
)

func TestFlexWikiHeaderAutoItemShrinksToAvailable(t *testing.T) {
	words := strings.Repeat("Wikipedia ", 40)
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; width: 400px;">
  <div style="width: 100px; flex: none;">A</div>
  <div style="flex: 1 1 auto;">`+words+`</div>
  <div style="width: 100px; flex: none;">C</div>
</div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 4 {
		t.Fatalf("found %d divs, want 4", len(divs))
	}
	if !almostEqual(divs[2].X, 100) || !almostEqual(divs[2].W, 200) {
		t.Errorf("auto item = X %v W %v, want X 100 W 200 (shrunk to available, not max-content)", divs[2].X, divs[2].W)
	}
	if !almostEqual(divs[3].X, 300) {
		t.Errorf("last item X = %v, want 300", divs[3].X)
	}
}

func TestFlexWikiHeaderNestedSearchShrinksToContainer(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; width: 1192px; gap: 16px;">
  <div style="display:flex; flex:none;"><div style="width:40px;height:32px;"></div><div style="width:180px;height:50px;"></div></div>
  <div style="display:flex; flex-grow:1;">
    <div style="flex-grow:1; position:relative;">
      <div style="max-width:500px; margin-right:12px;">
        <form style="display:flex; border:1px solid #000;">
          <div style="flex-grow:1; margin:-1px;"><div style="min-width:256px;"><input style="display:block; width:100%; box-sizing:border-box;"></div></div>
          <button style="flex-shrink:0; margin:-1px -1px -1px 0;">Tìm kiếm</button>
        </form>
      </div>
    </div>
    <nav style="display:flex; flex-shrink:1;"><div style="width:246px;height:16px;"></div></nav>
  </div>
</div>
</body></html>`, 1280)

	divs := findAllByTag(arena, "div")
	if len(divs) != 10 {
		t.Fatalf("found %d divs, want 10", len(divs))
	}
	search := divs[5]
	if !almostEqual(search.W, 710) {
		t.Errorf("search box W = %v, want 710 (Chromium width in GOOSIE-WIKIHEADER-001)", search.W)
	}
	navs := findAllByTag(arena, "nav")
	if len(navs) != 1 {
		t.Fatalf("found %d navs, want 1", len(navs))
	}
	if navs[0].X+navs[0].W > 1192 {
		t.Errorf("user links right edge = %v, want inside 1192 container", navs[0].X+navs[0].W)
	}
	if !almostEqual(navs[0].W, 246) {
		t.Errorf("user links W = %v, want 246", navs[0].W)
	}
}

func TestFlexWikiHeaderIconOnlyLabelIgnoresCollapsedText(t *testing.T) {
	arena := sessionSheets(t, `<html><head><style>
.lbl{display:inline-flex; align-items:center; min-width:32px; padding:8px; box-sizing:border-box;}
.ico{display:inline-block; width:20px; height:20px;}
.lbl .vh{display:block; position:absolute; width:1px; height:1px; margin:-1px; overflow:hidden;}
</style></head><body style="margin:0">
<div id="wrap"><label id="lbl" class="lbl"><span id="ico" class="ico"></span>

<span id="vh" class="vh">Bảng chọn chính</span>
	</label></div>
</body></html>`, 800)

	lbl := findByID(arena, "lbl")
	if lbl == nil {
		t.Fatal("missing label")
	}
	if !almostEqual(lbl.W, 20) {
		t.Errorf("label content W = %v, want 20 (icon only; collapsed whitespace and the abspos visually-hidden span add nothing)", lbl.W)
	}
}

func TestFlexColumnStretchReplacedFillsContainer(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="display:flex; flex-direction:column; width:800px;"><input id="in1"></div>
<div style="display:flex; flex-direction:column; width:800px;"><textarea id="ta1"></textarea></div>
<div style="display:flex; flex-direction:column; width:800px;"><select id="sel1"></select></div>
</body></html>`, 800)

	for _, id := range []string{"in1", "ta1", "sel1"} {
		o := findByID(arena, id)
		if o == nil {
			t.Fatalf("missing %s", id)
		}
		outer := o.W + o.PaddingLeft + o.PaddingRight + o.BorderLeft + o.BorderRight
		if !almostEqual(outer, 800) {
			t.Errorf("%s outer width = %v, want 800 (stretched to the column container, not intrinsic)", id, outer)
		}
	}
}
