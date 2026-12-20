package layout

import (
	"testing"
)

func TestComputeMotionOffsetAndRay(t *testing.T) {
	x, y := computeMotionOffset("path('M 0 0 L 100 100')", 50.0)
	if x <= 0 || y <= 0 {
		t.Errorf("computeMotionOffset = (%f, %f)", x, y)
	}

	rx, ry := computeRayOffset("0deg", 10.0)
	if rx != 0 || ry != -10 {
		t.Errorf("computeRayOffset = (%f, %f)", rx, ry)
	}
}
