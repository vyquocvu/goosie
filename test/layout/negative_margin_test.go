package layout_test

import (
	"testing"
)

func TestNegativeSiblingMarginCollapsesWithPositiveMargin(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="height: 50px; margin-bottom: 16px;"></div>
<div style="height: 20px; margin-top: -16px;"></div>
</body></html>`, 800)

	divs := findAllByTag(arena, "div")
	if len(divs) != 2 {
		t.Fatalf("found %d divs, want 2", len(divs))
	}
	if got := divs[1].Y; !almostEqual(got, 50) {
		t.Errorf("second div Y = %v, want 50 (16px bottom margin collapses with -16px top margin to 0)", got)
	}
}
