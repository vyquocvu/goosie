package paint

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type subpixelPenMetrics struct{}

func (subpixelPenMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return sizePx / 2
}

func (subpixelPenMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return 96
}

func (subpixelPenMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	return 12, 4, 16
}

func (subpixelPenMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	return 8 << 6
}

func subpixelPenGlyphs(t *testing.T, s *style.ComputedStyle, text string) []GlyphRun {
	t.Helper()
	list := NewList(0)
	b := NewBuilder(list, nil, 1, subpixelPenMetrics{})
	b.appendRunGlyphs(text, frame.Rect4(10, 0, 100, 20), s, frame.Color(0xFFFFFFFF), 1, nil, nil, false)
	cmds := list.All()
	if len(cmds) != 1 || cmds[0].Kind != CmdText {
		t.Fatalf("display list = %+v, want one text command", cmds)
	}
	return cmds[0].Text.Glyphs
}

func TestAppendRunGlyphsCarriesSubpixelPen(t *testing.T) {
	s := &style.ComputedStyle{FontSize: 16}
	glyphs := subpixelPenGlyphs(t, s, "abc")
	want := []struct{ x, sub int32 }{{10, 0}, {11, 32}, {13, 0}}
	if len(glyphs) != len(want) {
		t.Fatalf("glyph count = %d, want %d", len(glyphs), len(want))
	}
	for i, w := range want {
		if glyphs[i].X != w.x || glyphs[i].SubX != w.sub {
			t.Errorf("glyph %d at (%d + %d/64), want (%d + %d/64)", i, glyphs[i].X, glyphs[i].SubX, w.x, w.sub)
		}
		if glyphs[i].Size != 16 {
			t.Errorf("glyph %d size = %d, want 16", i, glyphs[i].Size)
		}
	}
}

func TestAppendRunGlyphsKeepsNegativePenFractional(t *testing.T) {
	s := &style.ComputedStyle{FontSize: 16, LetterSpacing: -2}
	glyphs := subpixelPenGlyphs(t, s, "ab")
	if len(glyphs) != 2 {
		t.Fatalf("glyph count = %d, want 2", len(glyphs))
	}
	if glyphs[0].X != 10 || glyphs[0].SubX != 0 {
		t.Errorf("first glyph at (%d + %d/64), want (10 + 0/64)", glyphs[0].X, glyphs[0].SubX)
	}
	if glyphs[1].X != 9 || glyphs[1].SubX != 32 {
		t.Errorf("second glyph at (%d + %d/64), want (9 + 32/64)", glyphs[1].X, glyphs[1].SubX)
	}
}
