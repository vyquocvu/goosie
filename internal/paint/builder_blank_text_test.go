package paint

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

func TestAppendRunGlyphsSkipsBlankAndControlWhitespace(t *testing.T) {
	list := NewList(0)
	b := NewBuilder(list, nil, 1, nil)
	s := style.DefaultStyle()
	s.FontSize = 16
	rect := frame.Rect4(0, 0, 100, 20)
	col := frame.RGB(0, 0, 0)

	for _, txt := range []string{"", " ", "   ", "\n", "\t", "\r", "\f", "\n\t\t\t ", "\r\n\t"} {
		if !isBlankText(txt) {
			t.Errorf("isBlankText(%q) = false, want true", txt)
		}
		b.appendRunGlyphs(txt, rect, &s, col, 1, nil, nil, true)
	}
	if got := list.Len(); got != 0 {
		t.Fatalf("expected 0 display commands for blank/control whitespace runs, got %d", got)
	}

	if isBlankText("a") || isBlankText(" \na") || isBlankText("\u00a0") {
		t.Errorf("isBlankText returned true for non-blank text")
	}
}
