package raster

import (
	"container/list"
	"image"
	"sync"

	"github.com/vyquocvu/goosie/internal/frame"
)

type glyphKey struct {
	r    rune
	size int32
	slot frame.FontSlot
	rot  int8
	sub  int32
}

type glyphVal struct {
	k glyphKey
	g Glyph
}

type AtlasStats struct {
	Entries   int
	Bytes     int64
	Budget    int64
	Evictions int64
	Hits      int64
	Misses    int64
}

type GlyphAtlas struct {
	mu     sync.Mutex
	fonts  *Fonts
	budget int64
	used   int64

	order *list.List
	index map[glyphKey]*list.Element
	stats AtlasStats
}

func NewGlyphAtlas(budget int64, f *Fonts) *GlyphAtlas {
	return &GlyphAtlas{
		fonts:  f,
		budget: budget,
		order:  list.New(),
		index:  map[glyphKey]*list.Element{},
		stats:  AtlasStats{Budget: budget},
	}
}

func (a *GlyphAtlas) Get(r rune, size int32, slot frame.FontSlot) Glyph {
	return a.GetRot(r, size, slot, 0)
}

func (a *GlyphAtlas) GetSubpixel(r rune, size int32, slot frame.FontSlot, sub int32) Glyph {
	return a.get(r, size, slot, 0, sub)
}

func (a *GlyphAtlas) GetRot(r rune, size int32, slot frame.FontSlot, rot int8) Glyph {
	return a.get(r, size, slot, rot, 0)
}

func (a *GlyphAtlas) get(r rune, size int32, slot frame.FontSlot, rot int8, sub int32) Glyph {
	if rot != 0 {
		sub = 0
	}
	sub &= 63
	k := glyphKey{r: r, size: size, slot: slot, rot: rot, sub: sub}
	a.mu.Lock()
	if el, ok := a.index[k]; ok {
		a.order.MoveToFront(el)
		a.stats.Hits++
		g := el.Value.(*glyphVal).g
		a.mu.Unlock()
		return g
	}
	a.mu.Unlock()
	g := a.fonts.GlyphSubpixel(size, r, slot, sub)
	if rot != 0 {
		g = rotateGlyph(g, rot)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if el, ok := a.index[k]; ok {
		a.order.MoveToFront(el)
		a.stats.Hits++
		return el.Value.(*glyphVal).g
	}
	a.stats.Misses++
	if !g.Ok || g.Mask == nil {
		return g
	}
	if a.budget <= 0 {
		return g
	}
	a.insert(k, g)
	return g
}

func (a *GlyphAtlas) GlyphBound(r rune, size int32, slot frame.FontSlot) (frame.Rect, bool) {
	g := a.Get(r, size, slot)
	if !g.Ok || g.Mask == nil {
		return frame.Rect{}, false
	}
	return g.Bounds, true
}

func (a *GlyphAtlas) insert(k glyphKey, g Glyph) {
	val := &glyphVal{k: k, g: g}
	el := a.order.PushFront(val)
	a.index[k] = el
	a.used += g.Bytes()
	for a.used > a.budget {
		back := a.order.Back()
		if back == nil || back == el {
			break
		}
		v := back.Value.(*glyphVal)
		a.used -= v.g.Bytes()
		delete(a.index, v.k)
		a.order.Remove(back)
		a.stats.Evictions++
	}
	a.refresh()
}

func (a *GlyphAtlas) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.order.Init()
	a.index = map[glyphKey]*list.Element{}
	a.used = 0
	a.stats.Entries = 0
	a.stats.Bytes = 0
}

func (a *GlyphAtlas) Stats() AtlasStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refresh()
	return a.stats
}

func (a *GlyphAtlas) refresh() {
	a.stats.Entries = len(a.index)
	a.stats.Bytes = a.used
}

func rotateGlyph(g Glyph, rot int8) Glyph {
	if rot == 0 || !g.Ok || (g.Mask == nil && len(g.Layers) == 0) {
		return g
	}
	src := g.Mask
	var sb image.Rectangle
	w, h := 0, 0
	if src != nil {
		sb = src.Bounds()
		w, h = sb.Dx(), sb.Dy()
	}
	dst := image.NewAlpha(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := src.Pix[(sb.Min.Y+y)*src.Stride+(sb.Min.X+x)]
			var dx, dy int
			if rot > 0 {
				dx, dy = h-1-y, x
			} else {
				dx, dy = y, w-1-x
			}
			dst.Pix[dy*dst.Stride+dx] = v
		}
	}
	out := g
	out.Mask = dst
	if len(g.Layers) > 0 {
		out.Layers = make([]ColorLayer, len(g.Layers))
		for i, layer := range g.Layers {
			rotated := layer
			if layer.Mask != nil {
				lb := layer.Mask.Bounds()
				lw, lh := lb.Dx(), lb.Dy()
				lmask := image.NewAlpha(image.Rect(0, 0, lh, lw))
				for y := 0; y < lh; y++ {
					for x := 0; x < lw; x++ {
						v := layer.Mask.Pix[(lb.Min.Y+y)*layer.Mask.Stride+(lb.Min.X+x)]
						var ddx, ddy int
						if rot > 0 {
							ddx, ddy = lh-1-y, x
						} else {
							ddx, ddy = y, lw-1-x
						}
						lmask.Pix[ddy*lmask.Stride+ddx] = v
					}
				}
				rotated.Mask = lmask
			}
			b := layer.Bounds
			if rot > 0 {
				rotated.Bounds = frame.Rect{X0: -b.Y1, Y0: b.X0, X1: -b.Y0, Y1: b.X1}
			} else {
				rotated.Bounds = frame.Rect{X0: b.Y0, Y0: -b.X1, X1: b.Y1, Y1: -b.X0}
			}
			out.Layers[i] = rotated
		}
	}
	b := g.Bounds
	if rot > 0 {
		out.Bounds = frame.Rect{X0: -b.Y1, Y0: b.X0, X1: -b.Y0, Y1: b.X1}
	} else {
		out.Bounds = frame.Rect{X0: b.Y0, Y0: -b.X1, X1: b.Y1, Y1: -b.X0}
	}
	return out
}
