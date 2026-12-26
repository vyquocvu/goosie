package engine

import (
	"reflect"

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

type faceGlyphCache struct {
	ascii      [128]int32
	nonASCII   map[rune]int32
	kern       map[uint64]int32
	line       [3]int32
	hasLine    bool
	xheight    int32
	hasXHeight bool
}

type cachedMetrics struct {
	base       layout.Metrics
	faces      map[faceMetricKey]*faceGlyphCache
	lastKey    faceMetricKey
	lastFace   *faceGlyphCache
	runeLine   map[glyphMetricKey][4]int32
	totalGlyph int
}

func isNilMetrics(m layout.Metrics) bool {
	if m == nil {
		return true
	}
	v := reflect.ValueOf(m)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func newCachedMetrics(base layout.Metrics) layout.Metrics {
	if isNilMetrics(base) {
		return nil
	}
	return &cachedMetrics{
		base:     base,
		faces:    make(map[faceMetricKey]*faceGlyphCache, 64),
		runeLine: make(map[glyphMetricKey][4]int32, 64),
	}
}

func (c *cachedMetrics) faceFor(sizePx int32, slot frame.FontSlot) *faceGlyphCache {
	k := faceMetricKey{slot: slot, size: sizePx}
	if c.lastFace != nil && c.lastKey == k {
		return c.lastFace
	}
	f := c.faces[k]
	if f == nil {
		if len(c.faces) >= faceMetricCap {
			clear(c.faces)
		}
		f = &faceGlyphCache{}
		c.faces[k] = f
	}
	c.lastKey = k
	c.lastFace = f
	return f
}

func (c *cachedMetrics) GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32 {
	return c.base.GlyphAdvance(sizePx, r, slot)
}

func (c *cachedMetrics) GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32 {
	f := c.faceFor(sizePx, slot)
	if uint32(r) < 128 {
		if v := f.ascii[r]; v != 0 {
			return v - 1
		}
		v := c.base.GlyphAdvanceFixed(sizePx, r, slot)
		f.ascii[r] = v + 1
		return v
	}
	if f.nonASCII != nil {
		if v, ok := f.nonASCII[r]; ok {
			return v
		}
	}
	v := c.base.GlyphAdvanceFixed(sizePx, r, slot)
	if c.totalGlyph >= glyphMetricCap {
		clear(c.faces)
		c.lastFace = nil
		c.totalGlyph = 0
		f = c.faceFor(sizePx, slot)
	}
	if f.nonASCII == nil {
		f.nonASCII = make(map[rune]int32, 64)
	}
	f.nonASCII[r] = v
	c.totalGlyph++
	return v
}

func (c *cachedMetrics) ShapeTextFixed(sizePx int32, text string, slot frame.FontSlot) ([]uint16, []int32, bool) {
	if sm, ok := c.base.(layout.ShapeMetrics); ok {
		return sm.ShapeTextFixed(sizePx, text, slot)
	}
	return nil, nil, false
}

func (c *cachedMetrics) SynthesizePosition(sizePx int32, text string, slot frame.FontSlot) bool {
	if vm, ok := c.base.(layout.PositionSynthMetrics); ok {
		return vm.SynthesizePosition(sizePx, text, slot)
	}
	return false
}

func (c *cachedMetrics) PairAdvanceFixed(sizePx int32, prev, curr rune, slot frame.FontSlot) int32 {
	km, ok := c.base.(layout.KernMetrics)
	if !ok {
		return 0
	}
	f := c.faceFor(sizePx, slot)
	k := (uint64(uint32(prev)) << 32) | uint64(uint32(curr))
	if f.kern != nil {
		if v, hit := f.kern[k]; hit {
			return v
		}
	}
	v := km.PairAdvanceFixed(sizePx, prev, curr, slot)
	if len(f.kern) < 4096 {
		if f.kern == nil {
			f.kern = make(map[uint64]int32, 64)
		}
		f.kern[k] = v
	}
	return v
}

func (c *cachedMetrics) MeasureASCIIWordFixed(sizePx int32, word string, slot frame.FontSlot) (int64, bool) {
	f := c.faceFor(sizePx, slot)
	km, hasKern := c.base.(layout.KernMetrics)
	var sum int64
	var prev rune
	for i := 0; i < len(word); i++ {
		b := word[i]
		if b >= 128 {
			return 0, false
		}
		v := f.ascii[b]
		if v == 0 {
			v = c.base.GlyphAdvanceFixed(sizePx, rune(b), slot)
			f.ascii[b] = v + 1
		} else {
			v--
		}
		sum += int64(v)
		r := rune(b)
		if hasKern && prev != 0 {
			k := (uint64(uint32(prev)) << 32) | uint64(uint32(r))
			var kv int32
			if f.kern != nil {
				var hit bool
				kv, hit = f.kern[k]
				if !hit {
					kv = km.PairAdvanceFixed(sizePx, prev, r, slot)
					if len(f.kern) < 4096 {
						f.kern[k] = kv
					}
				}
			} else {
				kv = km.PairAdvanceFixed(sizePx, prev, r, slot)
				f.kern = make(map[uint64]int32, 64)
				f.kern[k] = kv
			}
			sum += int64(kv)
		}
		prev = r
	}
	return sum, true
}

func (c *cachedMetrics) LineMetrics(sizePx int32, slot frame.FontSlot) (int32, int32, int32) {
	f := c.faceFor(sizePx, slot)
	if f.hasLine {
		return f.line[0], f.line[1], f.line[2]
	}
	a, d, h := c.base.LineMetrics(sizePx, slot)
	f.line = [3]int32{a, d, h}
	f.hasLine = true
	return a, d, h
}

func (c *cachedMetrics) RuneLineMetrics(sizePx int32, r rune, slot frame.FontSlot) (int32, int32, int32, bool) {
	k := glyphMetricKey{slot: slot, size: sizePx, r: r}
	if v, ok := c.runeLine[k]; ok {
		return v[0], v[1], v[2], v[3] != 0
	}
	var a, d, h int32
	var rok bool
	if rm, isRM := c.base.(layout.RuneMetrics); isRM {
		a, d, h, rok = rm.RuneLineMetrics(sizePx, r, slot)
	}
	if len(c.runeLine) >= glyphMetricCap {
		clear(c.runeLine)
	}
	flag := int32(0)
	if rok {
		flag = 1
	}
	c.runeLine[k] = [4]int32{a, d, h, flag}
	return a, d, h, rok
}

func (c *cachedMetrics) XHeightFixed(sizePx int32, slot frame.FontSlot) int32 {
	f := c.faceFor(sizePx, slot)
	if f.hasXHeight {
		return f.xheight
	}
	v := c.base.XHeightFixed(sizePx, slot)
	f.xheight = v
	f.hasXHeight = true
	return v
}
