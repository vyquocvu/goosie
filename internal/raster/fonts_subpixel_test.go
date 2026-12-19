package raster

import (
	"bytes"
	"image"
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func sameAlpha(a, b *image.Alpha) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	return bytes.Equal(a.Pix, b.Pix)
}

func TestGlyphSubpixelCachesPerPhase(t *testing.T) {
	f, err := NewEmbeddedFonts()
	if err != nil {
		t.Fatalf("NewEmbeddedFonts: %v", err)
	}
	slot := frame.FontSlot{}
	differed := false
	for _, r := range []rune{'H', 'o', 'W'} {
		a := f.GlyphSubpixel(16, r, slot, 0)
		b := f.GlyphSubpixel(16, r, slot, 32)
		if !a.Ok || !b.Ok {
			t.Fatalf("%q: phase glyphs not ok (%v, %v)", r, a.Ok, b.Ok)
		}
		if a.Advance != b.Advance {
			t.Errorf("%q: advance changed with phase: %d vs %d", r, a.Advance, b.Advance)
		}
		if !sameAlpha(a.Mask, b.Mask) || a.Bounds != b.Bounds {
			differed = true
		}
		again := f.GlyphSubpixel(16, r, slot, 32)
		if again.Mask != b.Mask {
			t.Errorf("%q: phase 32 mask not reused from the per-phase cache", r)
		}
	}
	if !differed {
		t.Fatal("no rune rasterized differently at phase 0 and phase 32")
	}
}

func TestGlyphAtlasKeysSubpixelPhasesApart(t *testing.T) {
	f, err := NewEmbeddedFonts()
	if err != nil {
		t.Fatalf("NewEmbeddedFonts: %v", err)
	}
	g := NewGlyphAtlas(1<<20, f)
	slot := frame.FontSlot{}
	g.GetSubpixel(16, 'H', slot, 0)
	first := g.Stats()
	g.GetSubpixel(16, 'H', slot, 0)
	second := g.Stats()
	if second.Hits != first.Hits+1 || second.Misses != first.Misses {
		t.Fatalf("repeat at phase 0: stats %+v after %+v, want one hit and no new miss", second, first)
	}
	g.GetSubpixel(16, 'H', slot, 32)
	third := g.Stats()
	if third.Misses != second.Misses+1 || third.Entries != second.Entries+1 {
		t.Fatalf("phase 32: stats %+v after %+v, want one miss and one new entry", third, second)
	}
}

func TestRasterizeTileHonorsGlyphSubpixelPhase(t *testing.T) {
	f, err := NewEmbeddedFonts()
	if err != nil {
		t.Fatalf("NewEmbeddedFonts: %v", err)
	}
	g := NewGlyphAtlas(1<<20, f)
	slot := frame.FontSlot{}
	render := func(sub int32) *frame.Bitmap {
		l := paint.NewList(1)
		l.Append(paint.DisplayCmd{
			Kind: paint.CmdText,
			Rect: frame.Rect4(0, 0, 64, 32),
			Text: paint.TextRun{
				Glyphs: []paint.GlyphRun{{Rune: 'H', X: 8, SubX: sub, Y: 24, Size: 16, Slot: slot}},
				Color:  frame.RGB(0, 0, 0),
			},
		})
		dl := l.Build(1).Publish()
		out := frame.NewBitmap(64, 32)
		if err := RasterizeTile(dl, frame.Rect4(0, 0, 64, 32), out, f, g, frame.TransparentBlack); err != nil {
			t.Fatalf("RasterizeTile: %v", err)
		}
		return out
	}
	a := render(0)
	b := render(32)
	ink := func(bm *frame.Bitmap) int {
		n := 0
		for i := 3; i < len(bm.RGBA); i += 4 {
			if bm.RGBA[i] != 0 {
				n++
			}
		}
		return n
	}
	if ink(a) == 0 {
		t.Fatal("phase 0 drew no ink")
	}
	if bytes.Equal(a.RGBA, b.RGBA) {
		t.Fatal("phase 0 and phase 32 blitted identical pixels; the phase never reached the tile")
	}
}
