package image

import "testing"

func TestSVGArcCompactFlags(t *testing.T) {
	subs := svgPath("M10 10a5 5 0 0110 0a5 5 0 10-10 0Z")
	if len(subs) != 1 || !subs[0].closed {
		t.Fatalf("svgPath compact arc flags returned %d subpaths (closed=%v), want 1 closed subpath", len(subs), len(subs) > 0 && subs[0].closed)
	}
	if len(subs[0].pts) < 4 {
		t.Fatalf("svgPath compact arc flags returned only %d points, want flattened arc", len(subs[0].pts))
	}
}
