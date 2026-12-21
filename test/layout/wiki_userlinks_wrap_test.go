package layout_test

import "testing"

func TestWikiUserLinksDoNotWrapWhenParentFits(t *testing.T) {
	arena := sessionH(t, `<!doctype html><html><body style="margin:0;font-size:10px">
<div style="display:flex;width:1072px">
  <div style="width:700px;height:32px">search</div>
  <nav style="display:flex"><div style="display:flex;margin:0;padding:0">
    <div id="i1" style="margin:0 4px"><a style="padding:0 4px" href="#"><span>Quyên góp</span></a></div>
    <div id="i2" style="margin:0 4px"><a style="padding:0 4px" href="#"><span>Tạo tài khoản</span></a></div>
    <div id="i3" style="margin:0 4px"><a style="padding:0 4px" href="#"><span>Đăng nhập</span></a></div>
  </div></nav>
</div>
</body></html>`, 1200, 200)
	i1, i2, i3 := findByID(arena, "i1"), findByID(arena, "i2"), findByID(arena, "i3")
	if i1 == nil || i2 == nil || i3 == nil {
		t.Fatalf("missing items: i1=%v i2=%v i3=%v", i1, i2, i3)
	}
	if i1.W < 45 || i2.W < 55 || i3.W < 45 {
		t.Fatalf("unexpectedly narrow flex items: i1.W=%v i2.W=%v i3.W=%v", i1.W, i2.W, i3.W)
	}
	if i1.W > 110 || i2.W > 120 || i3.W > 110 {
		t.Fatalf("flex items inflated from stale inline geometry: i1.W=%v i2.W=%v i3.W=%v", i1.W, i2.W, i3.W)
	}
	if i3.W > 110 {
		t.Fatalf("i3 stole sibling width: i3.W=%v", i3.W)
	}
}
