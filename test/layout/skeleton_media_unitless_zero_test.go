package layout_test

import "testing"

func TestSkeletonMediaQueryUnitlessZeroAppliesWidth(t *testing.T) {
	arena := sessionSheets(t, `<!DOCTYPE html><html><head><style>
@media screen and (min-width: 0) { .ld_BG { width: 25% } }
.wrap { width: 800px }
.ld_BG { display: block }
.sk { height: 0; padding-bottom: 100% }
</style></head><body style="margin:0">
<div id="wrap" class="wrap"><div id="bg" class="ld_BG"><div id="sk" class="sk"></div></div></div>
</body></html>`, 800)

	wrap := findByID(arena, "wrap")
	if wrap == nil {
		t.Fatal("wrap not found")
	}
	if !almostEqual(wrap.W, 800) {
		t.Errorf("wrap W = %v, want 800", wrap.W)
	}
	bg := findByID(arena, "bg")
	if bg == nil {
		t.Fatal("ld_BG not found")
	}
	if !almostEqual(bg.W, 200) {
		t.Errorf("ld_BG W = %v, want 200 (25%% of 800 via (min-width: 0))", bg.W)
	}
	sk := findByID(arena, "sk")
	if sk == nil {
		t.Fatal("skeleton not found")
	}
	if !almostEqual(sk.PaddingBottom, 200) {
		t.Errorf("skeleton padding-bottom = %v, want 200 (100%% of the 200px column)", sk.PaddingBottom)
	}
}
