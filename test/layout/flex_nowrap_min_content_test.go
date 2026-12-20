package layout_test

import (
	"testing"
)

func TestFlexNowrapItemMinContentIsFullText(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><div style="display:flex;width:50px;font-size:16px;font-family:serif">
<div style="white-space:nowrap">aaaa bbbb</div>
<div style="white-space:nowrap">cc</div>
</div></body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) < 3 {
		t.Fatalf("divs = %d, want at least 3", len(divs))
	}
	first := divs[1]
	if !almostEqual(first.W, 72) {
		t.Errorf("first nowrap item W = %v, want 72 (full text, not widest word)", first.W)
	}
	second := divs[2]
	if !almostEqual(second.W, 16) {
		t.Errorf("second nowrap item W = %v, want 16", second.W)
	}
}

func TestFlexNowrapItemWithoutWhitespaceStaysAtTextWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><div style="display:flex;width:50px;font-size:16px;font-family:serif">
<div style="white-space:nowrap">aaaa bbbb</div>
</div></body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) < 2 {
		t.Fatalf("divs = %d, want at least 2", len(divs))
	}
	if !almostEqual(divs[1].W, 72) {
		t.Errorf("nowrap item W = %v, want 72", divs[1].W)
	}
}

func TestFlexItemWhitespaceDoesNotInflateMaxContent(t *testing.T) {
	arena := session(t, `<html><body style="margin:0;font-size:16px;font-family:serif">
<ul style="display:flex;margin:0;padding:0;list-style:none;width:800px">
                <li>
                    <a style="padding:8px 0;font-weight:500;line-height:18px;text-transform:uppercase;display:flex;align-items:center;margin-right:8px;white-space:nowrap">ab cd</a>
                </li>
                <li>
                    <a style="padding:8px 0;font-weight:500;line-height:18px;text-transform:uppercase;display:flex;align-items:center;margin-right:8px;white-space:nowrap">ef</a>
                </li>
</ul></body></html>`, 800)

	as := findAllByTag(arena, "a")
	if len(as) != 2 {
		t.Fatalf("anchors = %d, want 2", len(as))
	}
	if !almostEqual(as[0].W, 40) {
		t.Errorf("anchor W = %v, want 40 (its own text width)", as[0].W)
	}
	lis := findAllByTag(arena, "li")
	if len(lis) != 2 {
		t.Fatalf("items = %d, want 2", len(lis))
	}
	if !almostEqual(lis[0].W, 48) {
		t.Errorf("item W = %v, want 48 (anchor 40 + margin 8)", lis[0].W)
	}
	if !almostEqual(lis[1].W, 24) {
		t.Errorf("second item W = %v, want 24 (anchor 16 + margin 8)", lis[1].W)
	}
}
