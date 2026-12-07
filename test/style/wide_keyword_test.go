package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestWideKeywordResetsBoxDimensions(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { width: 120px; height: 40px; min-width: 30px; max-width: 200px }
		 .x { width: initial; height: unset; min-width: unset; max-width: initial }`, "div")
	if s.Width != -1 {
		t.Errorf("Width = %v, want -1 for initial", s.Width)
	}
	if s.Height != -1 {
		t.Errorf("Height = %v, want -1 for unset", s.Height)
	}
	if s.MinWidth != 0 {
		t.Errorf("MinWidth = %v, want 0 for unset", s.MinWidth)
	}
	if s.MaxWidth != -1 {
		t.Errorf("MaxWidth = %v, want -1 for initial", s.MaxWidth)
	}
}

func TestWideKeywordInheritsBoxDimensions(t *testing.T) {
	s := styleFor(t, `<html><body style="width:321px"><div class="x">x</div></body></html>`,
		`.x { width: inherit }`, "div")
	if s.Width != 321 {
		t.Errorf("Width = %v, want 321 inherited", s.Width)
	}
}

func TestAnonymousBlockStyleResetsFlexItemProperties(t *testing.T) {
	parent := style.DefaultStyle()
	parent.FlexGrow = 2
	parent.FlexShrink = 3
	parent.FlexBasis = 40
	parent.Order = 5
	parent.AlignSelf = "center"
	s := style.AnonymousBlockStyle(&parent)
	if s.FlexGrow != 0 || s.FlexShrink != 1 || s.FlexBasis != -1 {
		t.Errorf("flex = %v %v %v, want 0 1 -1", s.FlexGrow, s.FlexShrink, s.FlexBasis)
	}
	if s.Order != 0 || s.AlignSelf != "" {
		t.Errorf("order = %v alignSelf = %q, want 0 and empty", s.Order, s.AlignSelf)
	}
	if s.Display != style.DisplayBlock {
		t.Errorf("Display = %v, want block", s.Display)
	}
}
