package engine

import (
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
)

type glyphMetricKey struct {
	slot frame.FontSlot
	size int32
	r    rune
}

type faceMetricKey struct {
	slot frame.FontSlot
	size int32
}

const (
	glyphMetricCap = 1 << 16
	faceMetricCap  = 1 << 12
)

type cachedMetrics struct {
	base    layout.Metrics
	glyph   map[glyphMetricKey]int32
	line    map[faceMetricKey][3]int32
	xheight map[faceMetricKey]int32
}

func newCachedMetrics(base layout.Metrics) layout.Metrics {
	if base == nil {
		return nil
	}
	return &cachedMetrics{
		base:    base,
		glyph:   make(map[glyphMetricKey]int32, 1024),
		line:    make(map[faceMetricKey][3]int32, 64),
		xheight: make(map[faceMetricKey]int32, 64),
	}
}

func (c *cachedMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return c.base.GlyphAdvance(sizePx, r, slot)
}

func (c *cachedMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	k := glyphMetricKey{slot: slot, size: sizePx, r: r}
	if v, ok := c.glyph[k]; ok {
		return v
	}
	v := c.base.GlyphAdvanceFixed(sizePx, r, slot)
	if len(c.glyph) >= glyphMetricCap {
		clear(c.glyph)
	}
	c.glyph[k] = v
	return v
}

func (c *cachedMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	k := faceMetricKey{slot: slot, size: sizePx}
	if v, ok := c.line[k]; ok {
		return v[0], v[1], v[2]
	}
	a, d, h := c.base.LineMetrics(sizePx, slot)
	if len(c.line) >= faceMetricCap {
		clear(c.line)
	}
	c.line[k] = [3]int32{a, d, h}
	return a, d, h
}

func (c *cachedMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	k := faceMetricKey{slot: slot, size: sizePx}
	if v, ok := c.xheight[k]; ok {
		return v
	}
	v := c.base.XHeightFixed(sizePx, slot)
	if len(c.xheight) >= faceMetricCap {
		clear(c.xheight)
	}
	c.xheight[k] = v
	return v
}
