package frame

import (
	"testing"
)

func TestFrameGeomRectOperations(t *testing.T) {
	r1 := Rect{X0: 0, Y0: 0, X1: 100, Y1: 100}
	r2 := Rect{X0: 50, Y0: 50, X1: 150, Y1: 150}

	if !r1.Intersects(r2) {
		t.Error("expected r1 and r2 to intersect")
	}

	inter := r1.Intersection(r2)
	if inter.X0 != 50 || inter.Y0 != 50 || inter.X1 != 100 || inter.Y1 != 100 {
		t.Errorf("Intersection = %v, want Rect(50,50 50x50)", inter)
	}

	union := r1.Union(r2)
	if union.X0 != 0 || union.Y0 != 0 || union.X1 != 150 || union.Y1 != 150 {
		t.Errorf("Union = %v, want Rect(0,0 150x150)", union)
	}

	pt := Point{X: 25, Y: 25}
	if !r1.Contains(pt) {
		t.Error("expected r1 to contain Point(25, 25)")
	}
}
