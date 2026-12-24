package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type tallStarMetrics struct{}

func (tallStarMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return 0
}

func (tallStarMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return 0
}

func (tallStarMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	return 19, 4, 23
}

func (tallStarMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	return 0
}

func (tallStarMetrics) RuneLineMetrics(sizePx int32, r rune, slot frame.FontSlot) (int32, int32, int32, bool) {
	if r == '★' {
		return 18, 2, 30, true
	}
	return 19, 4, 23, true
}

type plainSlotMetrics struct{}

func (plainSlotMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return 0
}

func (plainSlotMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return 0
}

func (plainSlotMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	return 19, 4, 23
}

func (plainSlotMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	return 0
}

func TestDemandOfRunUsesRuneFallbackHeight(t *testing.T) {
	sm := ofStrut(15, 4, 19, 8, 16)
	a := NewArena()
	a.Metrics = tallStarMetrics{}
	id, _ := a.Alloc()
	d := demandOfRun(a, textRun{text: "★", size: 20, lineH: -1, obj: id}, sm)
	if d.box.extent != 30 {
		t.Fatalf("star run extent = %v, want 30 (fallback face normal height)", d.box.extent)
	}
	if d.above+d.below != 30 {
		t.Fatalf("star run above+below = %v+%v, want 30", d.above, d.below)
	}
	a.Metrics = plainSlotMetrics{}
	d = demandOfRun(a, textRun{text: "★", size: 20, lineH: -1, obj: id}, sm)
	if d.box.extent != 23 {
		t.Fatalf("plain metrics star run extent = %v, want 23 (slot height)", d.box.extent)
	}
	a.Metrics = tallStarMetrics{}
	d = demandOfRun(a, textRun{text: "\u2605\ufe0f", size: 20, lineH: -1, obj: id}, sm)
	if d.box.extent != 23 {
		t.Fatalf("emoji-presented star run extent = %v, want 23 (VS16 sequence skips text fallback metrics)", d.box.extent)
	}
}

func TestDemandOfRunRuneHeightIgnoredWithDeclaredLineHeight(t *testing.T) {
	sm := ofStrut(15, 4, 19, 8, 16)
	a := NewArena()
	a.Metrics = tallStarMetrics{}
	id, obj := a.Alloc()
	obj.Style = &style.ComputedStyle{LineHeight: 25}
	d := demandOfRun(a, textRun{text: "★", size: 20, lineH: 25, obj: id}, sm)
	if d.box.extent != 25 {
		t.Fatalf("declared line-height run extent = %v, want 25", d.box.extent)
	}
}

func TestStrutSplitAndOfStrut(t *testing.T) {
	sm := ofStrut(10, 5, 20, 8, 16)
	if sm.asc != 10 || sm.desc != 5 {
		t.Errorf("ofStrut = %+v", sm)
	}

	above, below := strutSplit(10, 5, 20)
	if above != 12.5 || below != 7.5 {
		t.Errorf("strutSplit = (%f, %f), want (12.5, 7.5)", above, below)
	}
}
