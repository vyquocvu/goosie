package style_test

import "testing"

func TestClipRectAcceptsSpacesAndCommas(t *testing.T) {
	for _, decl := range []string{
		`clip: rect(1px 2px 3px 4px)`,
		`clip: rect(1px, 2px, 3px, 4px)`,
	} {
		s := styleFor(t, `<html><body><div class="x">x</div></body></html>`, `.x { `+decl+` }`, "div")
		if !s.HasClip {
			t.Fatalf("%s: HasClip = false, want true", decl)
		}
		if s.ClipTop != 1 || s.ClipRight != 2 || s.ClipBottom != 3 || s.ClipLeft != 4 {
			t.Errorf("%s: clip = %v %v %v %v, want 1 2 3 4", decl, s.ClipTop, s.ClipRight, s.ClipBottom, s.ClipLeft)
		}
	}
}
