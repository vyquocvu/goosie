package raster

import (
	"runtime"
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

func TestNilFontsMetricsDoNotPanic(t *testing.T) {
	var f *Fonts
	slot := frame.FontSlot{}
	if got := f.Glyph(16, 'a', slot); got.Ok || got.Advance != 0 {
		t.Fatalf("nil Fonts Glyph = %+v, want zero glyph", got)
	}
	if got := f.GlyphAdvance(16, 'a', slot); got != 0 {
		t.Fatalf("nil Fonts GlyphAdvance = %d, want 0", got)
	}
	if got := f.GlyphAdvanceFixed(16, 'a', slot); got != 0 {
		t.Fatalf("nil Fonts GlyphAdvanceFixed = %d, want 0", got)
	}
	if a, d, h := f.LineMetrics(16, slot); a != 0 || d != 0 || h != 0 {
		t.Fatalf("nil Fonts LineMetrics = %d/%d/%d, want 0/0/0", a, d, h)
	}
	if got := f.XHeightFixed(16, slot); got != 0 {
		t.Fatalf("nil Fonts XHeightFixed = %d, want 0", got)
	}
	if face, ok := f.FaceForRune(16, 'a', slot); face != nil || ok {
		t.Fatalf("nil Fonts FaceForRune = %v/%v, want nil/false", face, ok)
	}
	if face := f.Face(16, slot); face != nil {
		t.Fatalf("nil Fonts Face = %v, want nil", face)
	}
	if a, d, h, ok := f.RuneLineMetrics(16, 'a', slot); a != 0 || d != 0 || h != 0 || ok {
		t.Fatalf("nil Fonts RuneLineMetrics = %d/%d/%d/%v, want 0/0/0/false", a, d, h, ok)
	}
}

func TestRuneLineMetricsPrimaryAndStarFallback(t *testing.T) {
	f, err := NewFonts()
	if err != nil {
		t.Fatalf("NewFonts: %v", err)
	}
	slot := frame.FontSlot{}
	a, d, h, ok := f.RuneLineMetrics(20, 'X', slot)
	if !ok || a <= 0 || d < 0 || h < a {
		t.Fatalf("primary RuneLineMetrics(X) = %d/%d/%d/%v, want ok with positive ascent", a, d, h, ok)
	}
	starA, starD, starH, starOK := f.RuneLineMetrics(20, '★', slot)
	if !starOK {
		t.Skip("no fallback face for star on this host")
	}
	if runtime.GOOS == "darwin" {
		if starH != 30 {
			t.Fatalf("star fallback height at 20px = %d, want 30 (Hiragino-family face, as Chromium cascades)", starH)
		}
	} else if starA <= 0 || starD < 0 || starH < starA || starH < 20 {
		t.Fatalf("star fallback RuneLineMetrics at 20px = %d/%d/%d, want positive ascent, height>=ascent, height>=20", starA, starD, starH)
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
