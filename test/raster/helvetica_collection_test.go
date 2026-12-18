package raster

import (
	"os"
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/raster"
)

const helveticaCollectionPath = "/System/Library/Fonts/Helvetica.ttc"

func stemSlant(g raster.Glyph) int {
	if g.Mask == nil {
		return 0
	}
	b := g.Mask.Bounds()
	h := b.Dy()
	if h < 8 {
		return 0
	}
	centroid := func(lo, hi int) (int, int) {
		sum, n := 0, 0
		for y := lo; y < hi; y++ {
			row := g.Mask.Pix[y*g.Mask.Stride : y*g.Mask.Stride+b.Dx()]
			for x, a := range row {
				if a == 0 {
					continue
				}
				sum += x
				n++
			}
		}
		if n == 0 {
			return 0, 0
		}
		return sum / n, n
	}
	top, topN := centroid(0, h/4)
	bottom, bottomN := centroid(3*h/4, h)
	if topN == 0 || bottomN == 0 {
		return 0
	}
	return top - bottom
}

func inkCount(g raster.Glyph) int {
	if g.Mask == nil {
		return 0
	}
	n := 0
	for _, a := range g.Mask.Pix {
		if a != 0 {
			n++
		}
	}
	return n
}

func TestHelveticaCollectionMapsEachSlotToItsOwnFace(t *testing.T) {
	if _, err := os.Stat(helveticaCollectionPath); err != nil {
		t.Skip("Helvetica Neue collection is not installed")
	}
	f, err := raster.NewFonts()
	if err != nil {
		t.Fatalf("NewFonts: %v", err)
	}
	regular := f.Glyph(64, 'l', frame.FontSlot{Family: frame.FontHelvetica})
	italic := f.Glyph(64, 'l', frame.FontSlot{Family: frame.FontHelvetica, Italic: true})
	if !regular.Ok || !italic.Ok {
		t.Fatalf("Helvetica glyphs = regular %+v italic %+v, want both drawn", regular, italic)
	}
	if s := stemSlant(regular); s < -1 || s > 1 {
		t.Errorf("regular Helvetica stem slant = %d, want an upright face", s)
	}
	if s := stemSlant(italic); s <= 1 {
		t.Errorf("italic Helvetica stem slant = %d, want a slanted face", s)
	}

	regularH := f.Glyph(64, 'H', frame.FontSlot{Family: frame.FontHelvetica})
	boldH := f.Glyph(64, 'H', frame.FontSlot{Family: frame.FontHelvetica, Bold: true})
	lightH := f.Glyph(64, 'H', frame.FontSlot{Family: frame.FontHelvetica, Light: true})
	if inkCount(boldH) <= inkCount(regularH) {
		t.Errorf("bold Helvetica ink = %d, want more than regular %d", inkCount(boldH), inkCount(regularH))
	}
	if inkCount(lightH) >= inkCount(regularH) {
		t.Errorf("light Helvetica ink = %d, want less than regular %d", inkCount(lightH), inkCount(regularH))
	}
}
