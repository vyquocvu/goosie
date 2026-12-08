package layout_test

import "testing"

func TestBlockFormattingContextShrinksBesideFloat(t *testing.T) {
	for _, tc := range []struct{ name, decl string }{
		{"flow-root", "display:flow-root"},
		{"overflow hidden", "overflow:hidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			arena := session(t, `<html><body style="margin:0">
<div style="float:right;width:100px;height:200px"></div>
<div id="bfc" style="`+tc.decl+`"><p id="t" style="margin:0">text</p></div>
</body></html>`, 800)
			bfc := findByID(arena, "bfc")
			if bfc == nil {
				t.Fatal("missing box")
			}
			if !almostEqual(bfc.W, 700) {
				t.Errorf("BFC width = %v, want 700 beside a 100px float", bfc.W)
			}
		})
	}
}

func TestPlainBlockStillSpansBesideFloat(t *testing.T) {
	arena := session(t, `<html><body style="margin:0">
<div style="float:right;width:100px;height:200px"></div>
<div id="plain"><p style="margin:0">text</p></div>
</body></html>`, 800)
	plain := findByID(arena, "plain")
	if plain == nil {
		t.Fatal("missing box")
	}
	if !almostEqual(plain.W, 800) {
		t.Errorf("plain block width = %v, want 800", plain.W)
	}
}
