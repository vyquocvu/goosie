package raster

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

func TestGlyphSubpixelControlWhitespaceProducesNoTofu(t *testing.T) {
	f := &Fonts{}
	var slot frame.FontSlot
	for _, r := range []rune{'\t', '\n', '\r', '\f'} {
		g := f.GlyphSubpixel(16, r, slot, 0)
		if !g.Ok {
			t.Errorf("GlyphSubpixel(%q).Ok = false, want true", r)
		}
		if g.Missing {
			t.Errorf("GlyphSubpixel(%q).Missing = true, want false", r)
		}
		if g.Mask != nil {
			t.Errorf("GlyphSubpixel(%q) returned non-nil mask, want nil", r)
		}
	}
}
