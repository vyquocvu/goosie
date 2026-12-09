package raster

import (
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"github.com/vyquocvu/goosie/internal/frame"
)

func TestRoundedLineMetricsDescentCarriesRemainder(t *testing.T) {
	cases := []struct {
		name            string
		ascent, descent fixed.Int26_6
		height          fixed.Int26_6
		wantA, wantD    int32
		wantH           int32
	}{
		{"arial16Oracle", 927, 217, 1178, 14, 4, 18},
		{"oracle64Interval", 3756, 868, 4710, 59, 15, 74},
		{"arial64RealFixed", 3708, 868, 4710, 58, 16, 74},
		{"go16RealFixed", 968, 216, 1184, 15, 4, 19},
		{"arial12RealFixed", 695, 163, 883, 11, 3, 14},
		{"arial24RealFixed", 1391, 326, 1766, 22, 6, 28},
		{"ascentClampedToHeight", 1280, 64, 1152, 18, 0, 18},
		{"zero", 0, 0, 0, 0, 0, 0},
	}
	for _, tc := range cases {
		m := font.Metrics{Ascent: tc.ascent, Descent: tc.descent, Height: tc.height}
		a, d, h := roundedLineMetrics(m)
		if a != tc.wantA || d != tc.wantD || h != tc.wantH {
			t.Errorf("%s: roundedLineMetrics(ascent=%d descent=%d height=%d) = %d/%d/%d, want %d/%d/%d", tc.name, tc.ascent, tc.descent, tc.height, a, d, h, tc.wantA, tc.wantD, tc.wantH)
		}
		if a+d != h {
			t.Errorf("%s: ascent+descent = %d, want height %d", tc.name, a+d, h)
		}
	}
}

func TestLineMetricsAscentPlusDescentEqualsHeight(t *testing.T) {
	f, err := NewFonts()
	if err != nil {
		t.Fatalf("NewFonts: %v", err)
	}
	slots := []frame.FontSlot{{}, {Family: frame.FontArial}, {Family: frame.FontHelvetica}}
	for _, slot := range slots {
		for _, size := range []int32{12, 16, 20, 24, 32, 64} {
			a, d, h := f.LineMetrics(size, slot)
			if h <= 0 || a < 0 || d < 0 {
				t.Errorf("slot %+v size %d: LineMetrics = %d/%d/%d, want height > 0 and ascent, descent >= 0", slot, size, a, d, h)
				continue
			}
			if a+d != h {
				t.Errorf("slot %+v size %d: ascent+descent = %d+%d, want height %d", slot, size, a, d, h)
			}
		}
	}
}
