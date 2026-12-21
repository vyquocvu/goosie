package image

import "testing"

func TestSVGFillRuleFromInlineStyle(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40">
<path style="fill-rule:evenodd" fill="#000000" d="M0 0H40V40H0ZM10 10H30V30H10Z"/>
</svg>`
	img, err := Decode([]byte(svg))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	_, _, _, aCenter := img.At(20, 20).RGBA()
	if aCenter != 0 {
		t.Fatalf("center alpha = %d, want 0 (evenodd hole from inline style)", aCenter)
	}
	_, _, _, aEdge := img.At(5, 5).RGBA()
	if aEdge == 0 {
		t.Fatalf("edge alpha = 0, want opaque fill")
	}
}
