package engine

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

type countingMetrics struct {
	glyphCalls int
	lineCalls  int
	xhCalls    int
	runeCalls  int
}

func (m *countingMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return m.GlyphAdvanceFixed(sizePx, r, slot)
}

func (m *countingMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	m.glyphCalls++
	return sizePx + int32(r)
}

func (m *countingMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	m.lineCalls++
	return sizePx, sizePx / 2, sizePx + sizePx/2
}

func (m *countingMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	m.xhCalls++
	return sizePx / 2
}

func (m *countingMetrics) RuneLineMetrics(sizePx int32, r rune, slot frame.FontSlot) (int32, int32, int32, bool) {
	m.runeCalls++
	if r == '★' {
		return 18, 2, 30, true
	}
	return sizePx, sizePx / 2, sizePx + sizePx/2, true
}

func TestCachedMetricsAnswersRepeatedQueriesFromCache(t *testing.T) {
	base := &countingMetrics{}
	c := newCachedMetrics(base)
	slot := frame.FontSlot{}

	if got := c.GlyphAdvanceFixed(16, 'a', slot); got != 16+'a' {
		t.Fatalf("GlyphAdvanceFixed = %d, want %d", got, 16+'a')
	}
	if got := c.GlyphAdvanceFixed(16, 'a', slot); got != 16+'a' {
		t.Fatalf("GlyphAdvanceFixed repeat = %d, want %d", got, 16+'a')
	}
	c.GlyphAdvanceFixed(16, 'b', slot)
	c.GlyphAdvanceFixed(17, 'a', slot)
	if base.glyphCalls != 3 {
		t.Fatalf("base glyph calls = %d, want 3", base.glyphCalls)
	}

	a, d, h := c.LineMetrics(16, slot)
	if a != 16 || d != 8 || h != 24 {
		t.Fatalf("LineMetrics = %d,%d,%d, want 16,8,24", a, d, h)
	}
	c.LineMetrics(16, slot)
	if base.lineCalls != 1 {
		t.Fatalf("base line calls = %d, want 1", base.lineCalls)
	}

	if got := c.XHeightFixed(16, slot); got != 8 {
		t.Fatalf("XHeightFixed = %d, want 8", got)
	}
	c.XHeightFixed(16, slot)
	if base.xhCalls != 1 {
		t.Fatalf("base xheight calls = %d, want 1", base.xhCalls)
	}
}

func TestCachedMetricsStaysCorrectPastCapacity(t *testing.T) {
	base := &countingMetrics{}
	c := newCachedMetrics(base)

	for i := 0; i < glyphMetricCap+16; i++ {
		r := rune(i)
		if got := c.GlyphAdvanceFixed(12, r, frame.FontSlot{}); got != 12+int32(r) {
			t.Fatalf("GlyphAdvanceFixed(%d) = %d, want %d", r, got, 12+int32(r))
		}
	}
	if got := c.GlyphAdvanceFixed(12, 'a', frame.FontSlot{}); got != 12+'a' {
		t.Fatalf("GlyphAdvanceFixed after cap clear = %d, want %d", got, 12+'a')
	}
}

func TestCachedMetricsRuneLineMetricsCachesAndForwards(t *testing.T) {
	base := &countingMetrics{}
	c := newCachedMetrics(base)
	rm, ok := c.(interface {
		RuneLineMetrics(sizePx int32, r rune, slot frame.FontSlot) (int32, int32, int32, bool)
	})
	if !ok {
		t.Fatal("cachedMetrics does not expose RuneLineMetrics")
	}
	a, d, h, rok := rm.RuneLineMetrics(20, '★', frame.FontSlot{})
	if !rok || a != 18 || d != 2 || h != 30 {
		t.Fatalf("RuneLineMetrics(star) = %d/%d/%d/%v, want 18/2/30/true", a, d, h, rok)
	}
	if _, _, _, _ = rm.RuneLineMetrics(20, '★', frame.FontSlot{}); base.runeCalls != 1 {
		t.Fatalf("base rune calls = %d after repeat, want 1 (cached)", base.runeCalls)
	}
}

func TestCachedMetricsNilBase(t *testing.T) {
	if got := newCachedMetrics(nil); got != nil {
		t.Fatalf("newCachedMetrics(nil) = %v, want nil", got)
	}
}

func TestCachedMetricsTypedNilBase(t *testing.T) {
	var base *countingMetrics
	if got := newCachedMetrics(base); got != nil {
		t.Fatalf("newCachedMetrics(typed nil) = %v, want nil", got)
	}
}

func TestNewSessionWithTypedNilMetrics(t *testing.T) {
	var base *countingMetrics
	sess, err := NewSession(`<html><body><p>typed nil metrics</p></body></html>`, nil, 400, WithMetrics(base))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	if list == nil {
		t.Fatal("PaintChecked returned nil list")
	}
}
