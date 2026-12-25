package frame

import "math"

type Radius struct{ X, Y float32 }

type Corners struct{ TL, TR, BR, BL Radius }

func (c Corners) Empty() bool { return c == Corners{} }

func (c Corners) Scaled(scale float32) Corners {
	mul := func(r Radius) Radius { return Radius{X: r.X * scale, Y: r.Y * scale} }
	return Corners{TL: mul(c.TL), TR: mul(c.TR), BR: mul(c.BR), BL: mul(c.BL)}
}

func (c Corners) Normalized(w, h float32) Corners {
	if c.Empty() || w <= 0 || h <= 0 {
		return c
	}
	k := float32(1)
	fit := func(sum, side float32) float32 {
		if sum <= side || sum <= 0 {
			return 1
		}
		return side / sum
	}
	if v := fit(c.TL.X+c.TR.X, w); v < k {
		k = v
	}
	if v := fit(c.BL.X+c.BR.X, w); v < k {
		k = v
	}
	if v := fit(c.TL.Y+c.BL.Y, h); v < k {
		k = v
	}
	if v := fit(c.TR.Y+c.BR.Y, h); v < k {
		k = v
	}
	if k >= 1 {
		return c
	}
	scale := func(r Radius) Radius { return Radius{X: r.X * k, Y: r.Y * k} }
	return Corners{TL: scale(c.TL), TR: scale(c.TR), BR: scale(c.BR), BL: scale(c.BL)}
}

func (c Corners) Shrunk(top, right, bottom, left int32) Corners {
	sub := func(r Radius, w, h int32) Radius {
		out := Radius{}
		if v := r.X - float32(w); v > 0 {
			out.X = v
		}
		if v := r.Y - float32(h); v > 0 {
			out.Y = v
		}
		return out
	}
	return Corners{
		TL: sub(c.TL, left, top),
		TR: sub(c.TR, right, top),
		BR: sub(c.BR, right, bottom),
		BL: sub(c.BL, left, bottom),
	}
}

func (c Corners) Expanded(d float32) Corners {
	grow := func(r Radius) Radius {
		if r.X <= 0 && r.Y <= 0 {
			return r
		}
		out := Radius{X: r.X + d, Y: r.Y + d}
		if out.X < 0 {
			out.X = 0
		}
		if out.Y < 0 {
			out.Y = 0
		}
		return out
	}
	return Corners{TL: grow(c.TL), TR: grow(c.TR), BR: grow(c.BR), BL: grow(c.BL)}
}

func (c Corners) Contains(x0, y0, x1, y1, px, py float32) bool {
	if px < x0 || px >= x1 || py < y0 || py >= y1 {
		return false
	}
	if c.Empty() {
		return true
	}
	in := func(r Radius, cx, cy float32) bool {
		if r.X <= 0 || r.Y <= 0 {
			return true
		}
		dx, dy := px-cx, py-cy
		return (dx*dx)/(r.X*r.X)+(dy*dy)/(r.Y*r.Y) <= 1
	}
	switch {
	case px < x0+c.TL.X && py < y0+c.TL.Y:
		return in(c.TL, x0+c.TL.X, y0+c.TL.Y)
	case px >= x1-c.TR.X && py < y0+c.TR.Y:
		return in(c.TR, x1-c.TR.X, y0+c.TR.Y)
	case px >= x1-c.BR.X && py >= y1-c.BR.Y:
		return in(c.BR, x1-c.BR.X, y1-c.BR.Y)
	case px < x0+c.BL.X && py >= y1-c.BL.Y:
		return in(c.BL, x0+c.BL.X, y1-c.BL.Y)
	}
	return true
}

type RingClip struct {
	Outer    Rect
	OuterRad Corners
	Inner    Rect
	InnerRad Corners
}

func (r RingClip) Translate(dx, dy int32) RingClip {
	return RingClip{
		Outer:    r.Outer.Translate(dx, dy),
		OuterRad: r.OuterRad,
		Inner:    r.Inner.Translate(dx, dy),
		InnerRad: r.InnerRad,
	}
}

func (r RingClip) Contains(px, py float32) bool {
	if !r.OuterRad.Contains(float32(r.Outer.X0), float32(r.Outer.Y0), float32(r.Outer.X1), float32(r.Outer.Y1), px, py) {
		return false
	}
	if r.InnerRad.Contains(float32(r.Inner.X0), float32(r.Inner.Y0), float32(r.Inner.X1), float32(r.Inner.Y1), px, py) {
		return false
	}
	return true
}

func (r RingClip) RowSegments(y int) [][2]float32 {
	ox0, ox1 := r.OuterRad.spanAt(r.Outer, y)
	if y < int(r.Inner.Y0) || y >= int(r.Inner.Y1) {
		return [][2]float32{{ox0, ox1}}
	}
	ix0, ix1 := r.InnerRad.spanAt(r.Inner, y)
	if ix0 <= ox0 {
		return [][2]float32{{ix1, ox1}}
	}
	if ix1 >= ox1 {
		return [][2]float32{{ox0, ix0}}
	}
	return [][2]float32{{ox0, ix0}, {ix1, ox1}}
}

func (b *Bitmap) FillRing(ring RingClip, clip Rect, c Color, writes *int64) {
	cl := ring.Outer.Intersection(b.Bounds()).Intersection(clip)
	if cl.Empty() {
		return
	}
	if writes != nil {
		*writes += int64(cl.W()) * int64(cl.H())
	}
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		for _, seg := range ring.RowSegments(y) {
			x0, x1 := seg[0], seg[1]
			if x0 < float32(cl.X0) {
				x0 = float32(cl.X0)
			}
			if x1 > float32(cl.X1) {
				x1 = float32(cl.X1)
			}
			b.fillRowCover(y, x0, x1, c)
		}
	}
}

func (b *Bitmap) FillRounded(r Rect, rad Corners, c Color, writes *int64) {
	if rad.Empty() {
		b.FillRect(r, c, writes)
		return
	}
	cl := r.Intersection(b.Bounds())
	if cl.Empty() {
		return
	}
	if writes != nil {
		*writes += int64(cl.W()) * int64(cl.H())
	}
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		x0, x1 := rad.spanAt(r, y)
		if x0 < float32(cl.X0) {
			x0 = float32(cl.X0)
		}
		if x1 > float32(cl.X1) {
			x1 = float32(cl.X1)
		}
		b.fillRowCover(y, x0, x1, c)
	}
}

func (b *Bitmap) StrokeRounded(r Rect, rad Corners, top, right, bottom, left int32, ct, cr, cb, cl Color, writes *int64) {
	if rad.Empty() {
		return
	}
	bounds := r.Intersection(b.Bounds())
	if bounds.Empty() {
		return
	}
	inner := Rect{X0: r.X0 + left, Y0: r.Y0 + top, X1: r.X1 - right, Y1: r.Y1 - bottom}
	innerRad := rad.Shrunk(top, right, bottom, left).Normalized(float32(inner.W()), float32(inner.H()))
	if writes != nil {
		*writes += int64(bounds.W()) * int64(bounds.H())
	}
	for y := int(bounds.Y0); y < int(bounds.Y1); y++ {
		x0, x1 := rad.spanAt(r, y)
		switch {
		case y < int(r.Y0)+int(top):
			b.fillRowCover(y, x0, x1, ct)
		case y >= int(r.Y1)-int(bottom):
			b.fillRowCover(y, x0, x1, cb)
		default:
			ix0, ix1 := innerRad.spanAt(inner, y)
			b.fillRowCover(y, x0, ix0, cl)
			b.fillRowCover(y, ix1, x1, cr)
		}
	}
}

func (c Corners) spanAt(r Rect, y int) (x0, x1 float32) {
	x0, x1 = float32(r.X0), float32(r.X1)
	dy := float32(y) + 0.5 - float32(r.Y0)
	db := float32(r.Y1) - float32(y) - 0.5
	if dy < 0 {
		dy = 0
	}
	if db < 0 {
		db = 0
	}
	if i := arcInset(c.TL, dy); x0 < float32(r.X0)+i {
		x0 = float32(r.X0) + i
	}
	if i := arcInset(c.TR, dy); x1 > float32(r.X1)-i {
		x1 = float32(r.X1) - i
	}
	if i := arcInset(c.BL, db); x0 < float32(r.X0)+i {
		x0 = float32(r.X0) + i
	}
	if i := arcInset(c.BR, db); x1 > float32(r.X1)-i {
		x1 = float32(r.X1) - i
	}
	if x1 < x0 {
		x1 = x0
	}
	return
}

func arcInset(rad Radius, d float32) float32 {
	if rad.X <= 0 || rad.Y <= 0 || d >= rad.Y {
		return 0
	}
	t := (rad.Y - d) / rad.Y
	if t > 1 {
		t = 1
	}
	return rad.X * (1 - float32(math.Sqrt(float64(1-t*t))))
}

func (b *Bitmap) fillRowCover(y int, x0, x1 float32, c Color) {
	if x1 <= x0 {
		return
	}
	if x0 == float32(int32(x0)) && x1 == float32(int32(x1)) {
		b.FillRect(Rect4(int32(x0), int32(y), int32(x1), int32(y)+1), c, nil)
		return
	}
	leftPixel := int(math.Floor(float64(x0)))
	rightPixel := int(math.Floor(float64(x1)))

	if leftPixel == rightPixel {
		cov := x1 - x0
		if cov > 0.001 {
			if cov >= 0.999 {
				b.FillRect(Rect4(int32(leftPixel), int32(y), int32(leftPixel+1), int32(y)+1), c, nil)
			} else {
				b.Set(leftPixel, y, BlendOver(b.At(leftPixel, y), ScaleColor(c, cov)))
			}
		}
		return
	}

	leftCov := float32(float64(leftPixel+1) - float64(x0))
	if leftCov >= 0.999 {
		b.FillRect(Rect4(int32(leftPixel), int32(y), int32(leftPixel+1), int32(y)+1), c, nil)
	} else if leftCov > 0.001 {
		b.Set(leftPixel, y, BlendOver(b.At(leftPixel, y), ScaleColor(c, leftCov)))
	}

	if rightPixel > leftPixel+1 {
		b.FillRect(Rect4(int32(leftPixel+1), int32(y), int32(rightPixel), int32(y)+1), c, nil)
	}

	rightCov := float32(float64(x1) - float64(rightPixel))
	if rightCov >= 0.999 {
		b.FillRect(Rect4(int32(rightPixel), int32(y), int32(rightPixel+1), int32(y)+1), c, nil)
	} else if rightCov > 0.001 {
		b.Set(rightPixel, y, BlendOver(b.At(rightPixel, y), ScaleColor(c, rightCov)))
	}
}

func ScaleColor(c Color, k float32) Color {
	s := func(v uint8) uint32 { return uint32(float32(v) * k) }
	return Color(s(c.R())<<24 | s(c.G())<<16 | s(c.B())<<8 | s(c.A()))
}
