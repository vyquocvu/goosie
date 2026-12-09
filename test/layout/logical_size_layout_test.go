package layout_test

import (
	"testing"
)

func TestLogicalSizeBlockSizeOnVerticalFlexContainer(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; writing-mode: vertical-lr;">
<div id="s" style="display: flex; block-size: 100px; inline-size: 300px;">
  <div id="a" style="width: 50px; height: 20px;"></div>
</div>
</body></html>`, 800)

	s := findByID(arena, "s")
	if s == nil {
		t.Fatal("missing flex container")
	}
	if !almostEqual(s.W, 100) {
		t.Errorf("container W = %v, want 100 (block-size in vertical-lr is the physical width)", s.W)
	}
	if !almostEqual(s.H, 300) {
		t.Errorf("container H = %v, want 300 (inline-size in vertical-lr is the physical height)", s.H)
	}
}
