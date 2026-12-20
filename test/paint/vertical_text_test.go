package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/paint"
)

func verticalGlyphs(t *testing.T, cmds []paint.DisplayCmd, first, second rune) (paint.GlyphRun, paint.GlyphRun) {
	t.Helper()
	var a, b paint.GlyphRun
	foundA, foundB := false, false
	for _, cmd := range cmds {
		if cmd.Kind != paint.CmdText {
			continue
		}
		for _, g := range cmd.Text.Glyphs {
			if g.Rune == first && !foundA {
				a, foundA = g, true
			}
			if g.Rune == second && !foundB {
				b, foundB = g, true
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("glyphs %q and %q not both painted", first, second)
	}
	return a, b
}

func TestVerticalTextGlyphsAdvanceDownward(t *testing.T) {
	cmds := controlCommands(t, `<style>div { writing-mode: vertical-rl; height: 200px; font-size: 20px; line-height: 20px; color: black; }</style><div>ab</div>`)
	a, b := verticalGlyphs(t, cmds, 'a', 'b')
	if a.X != b.X {
		t.Errorf("glyph X = %d and %d, want equal (shared vertical baseline)", a.X, b.X)
	}
	if !(b.Y > a.Y) {
		t.Errorf("glyph Y = %d then %d, want advancing downward in vertical-rl", a.Y, b.Y)
	}
}

func TestSidewaysLRTextGlyphsAdvanceUpward(t *testing.T) {
	cmds := controlCommands(t, `<style>div { writing-mode: sideways-lr; height: 200px; font-size: 20px; line-height: 20px; color: black; }</style><div>ab</div>`)
	a, b := verticalGlyphs(t, cmds, 'a', 'b')
	if a.X != b.X {
		t.Errorf("glyph X = %d and %d, want equal (shared vertical baseline)", a.X, b.X)
	}
	if !(b.Y < a.Y) {
		t.Errorf("glyph Y = %d then %d, want advancing upward in sideways-lr", a.Y, b.Y)
	}
}
