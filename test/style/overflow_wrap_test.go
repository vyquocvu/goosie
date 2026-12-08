package style_test

import "testing"

func TestOverflowWrapParsesInheritsAndAliases(t *testing.T) {
	s := styleFor(t, `<html><body><div class="p">x</div></body></html>`, `.p { overflow-wrap: break-word }`, "div")
	if s.OverflowWrap != "break-word" {
		t.Errorf("overflow-wrap = %q, want break-word", s.OverflowWrap)
	}
	s = styleFor(t, `<html><body><div class="p"><span class="c">x</span></div></body></html>`, `.p { overflow-wrap: anywhere }`, "span")
	if s.OverflowWrap != "anywhere" {
		t.Errorf("inherited overflow-wrap = %q, want anywhere", s.OverflowWrap)
	}
	s = styleFor(t, `<html><body><div class="p">x</div></body></html>`, `.p { word-wrap: break-word }`, "div")
	if s.OverflowWrap != "break-word" {
		t.Errorf("word-wrap alias = %q, want break-word", s.OverflowWrap)
	}
}
