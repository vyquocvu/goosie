package frame

import (
	"image"
	"image/color"
	"math"
)

type Color uint32

func RGBA(r, g, b, a uint8) Color {
	if a == 255 {
		return Color(uint32(r)<<24 | uint32(g)<<16 | uint32(b)<<8 | 255)
	}
	ra := uint32(r) * uint32(a) / 255
	ga := uint32(g) * uint32(a) / 255
	ba := uint32(b) * uint32(a) / 255
	return Color(ra<<24 | ga<<16 | ba<<8 | uint32(a))
}

func RGB(r, g, b uint8) Color { return RGBA(r, g, b, 255) }

func (c Color) A() uint8 { return uint8(c & 0xFF) }

func (c Color) R() uint8 { return uint8(c >> 24) }

func (c Color) G() uint8 { return uint8(c >> 16 & 0xFF) }

func (c Color) B() uint8 { return uint8(c >> 8 & 0xFF) }

func (c Color) RGBA() color.RGBA { return color.RGBA{R: c.R(), G: c.G(), B: c.B(), A: c.A()} }

func AsColor(c color.RGBA) Color {
	return Color(uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A))
}

func (c Color) Opaque() bool { return c.A() == 255 }

const TransparentBlack Color = 0

func BlendOver(dst, src Color) Color {
	sa := uint32(src.A())
	if sa == 255 {
		return src
	}
	if sa == 0 {
		return dst
	}
	inv := 255 - sa
	r := (uint32(src.R())*255 + uint32(dst.R())*inv + 127) / 255
	g := (uint32(src.G())*255 + uint32(dst.G())*inv + 127) / 255
	b := (uint32(src.B())*255 + uint32(dst.B())*inv + 127) / 255
	a := (uint32(src.A())*255 + uint32(dst.A())*inv + 127) / 255
	return Color(r<<24 | g<<16 | b<<8 | a)
}

func BlendWith(dst, src Color, mode string) Color {
	if mode == "" || mode == "normal" {
		return BlendOver(dst, src)
	}
	sa := uint32(src.A())
	ba := uint32(dst.A())
	if sa == 0 {
		return dst
	}
	if sa == 255 && ba == 255 {
		r := blendChannel(mode, float64(dst.R())/255, float64(src.R())/255)
		g := blendChannel(mode, float64(dst.G())/255, float64(src.G())/255)
		b := blendChannel(mode, float64(dst.B())/255, float64(src.B())/255)
		return Color(clampByte(r)<<24 | clampByte(g)<<16 | clampByte(b)<<8 | 255)
	}
	as := float64(sa) / 255
	ab := float64(ba) / 255
	ao := as + ab*(1-as)
	if ao <= 0 {
		return TransparentBlack
	}
	straight := func(c Color, ch uint8, a uint32) float64 {
		if a == 0 {
			return 0
		}
		return float64(ch) / float64(a)
	}
	mix := func(d uint8, s uint8) uint32 {
		cb := straight(dst, d, ba)
		cs := straight(src, s, sa)
		co := as*(1-ab)*cs + as*ab*blendChannel(mode, cb, cs) + (1-as)*ab*cb
		return clampByte(co)
	}
	return Color(mix(dst.R(), src.R())<<24 | mix(dst.G(), src.G())<<16 | mix(dst.B(), src.B())<<8 | clampByte(ao))
}

func clampByte(v float64) uint32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 255
	}
	return uint32(v*255 + 0.5)
}

func blendChannel(mode string, cb, cs float64) float64 {
	switch mode {
	case "multiply":
		return cb * cs
	case "screen":
		return cb + cs - cb*cs
	case "overlay":
		if cb <= 0.5 {
			return 2 * cb * cs
		}
		return 1 - 2*(1-cb)*(1-cs)
	case "darken":
		if cb < cs {
			return cb
		}
		return cs
	case "lighten":
		if cb > cs {
			return cb
		}
		return cs
	case "color-dodge":
		if cs >= 1 {
			return 1
		}
		v := cb / (1 - cs)
		if v > 1 {
			return 1
		}
		return v
	case "color-burn":
		if cs <= 0 {
			return 0
		}
		v := 1 - (1-cb)/cs
		if v < 0 {
			return 0
		}
		return v
	case "hard-light":
		if cs <= 0.5 {
			return 2 * cb * cs
		}
		return 1 - 2*(1-cb)*(1-cs)
	case "soft-light":
		if cs <= 0.5 {
			return cb - (1-2*cs)*cb*(1-cb)
		}
		d := softLightD(cb)
		return cb + (2*cs-1)*(d-cb)
	case "difference":
		if cb > cs {
			return cb - cs
		}
		return cs - cb
	case "exclusion":
		return cb + cs - 2*cb*cs
	}
	return cs
}

func softLightD(cb float64) float64 {
	if cb <= 0.25 {
		return ((16*cb-12)*cb + 4) * cb
	}
	return math.Sqrt(cb)
}

func BlendOverCoverage(dst Color, c Color, cov uint8) Color {
	if cov == 255 {
		return c
	}
	if cov == 0 {
		return dst
	}
	ca := uint32(cov)
	inv := 255 - ca
	r := (uint32(c.R())*ca + uint32(dst.R())*inv + 127) / 255
	g := (uint32(c.G())*ca + uint32(dst.G())*inv + 127) / 255
	b := (uint32(c.B())*ca + uint32(dst.B())*inv + 127) / 255
	a := (uint32(c.A())*ca + uint32(dst.A())*inv + 127) / 255
	return Color(r<<24 | g<<16 | b<<8 | a)
}

type Bitmap struct {
	RGBA   []byte
	W, H   int
	Stride int
}

func NewBitmap(w, h int) *Bitmap {
	if w <= 0 || h <= 0 {
		return &Bitmap{}
	}
	stride := w * 4
	return &Bitmap{RGBA: make([]byte, stride*h), W: w, H: h, Stride: stride}
}

func (b *Bitmap) Empty() bool { return b == nil || len(b.RGBA) == 0 || b.W <= 0 || b.H <= 0 }

func (b *Bitmap) Bounds() Rect { return Rect4(0, 0, int32(b.W), int32(b.H)) }

func (b *Bitmap) Size() Size { return Size{W: int32(b.W), H: int32(b.H)} }

func (b *Bitmap) Bytes() int64 { return int64(len(b.RGBA)) }

func (b *Bitmap) AsRGBA() *image.RGBA {
	return &image.RGBA{Pix: b.RGBA, Stride: b.Stride, Rect: image.Rect(0, 0, b.W, b.H)}
}

func (b *Bitmap) Reset() { clear(b.RGBA) }

func (b *Bitmap) Pix(x, y int) []byte {
	o := y*b.Stride + x*4
	return b.RGBA[o : o+4 : o+4]
}

func (b *Bitmap) At(x, y int) Color {
	if x < 0 || y < 0 || x >= b.W || y >= b.H {
		return TransparentBlack
	}
	p := b.Pix(x, y)
	return Color(uint32(p[0])<<24 | uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3]))
}

func (b *Bitmap) Set(x, y int, c Color) {
	if x < 0 || y < 0 || x >= b.W || y >= b.H {
		return
	}
	p := b.Pix(x, y)
	p[0] = byte(c >> 24)
	p[1] = byte(c >> 16)
	p[2] = byte(c >> 8)
	p[3] = byte(c)
}

func (b *Bitmap) FillRect(r Rect, c Color, writes *int64) {
	cl := r.Intersection(b.Bounds())
	if cl.Empty() {
		return
	}
	if writes != nil {
		*writes += int64(cl.W()) * int64(cl.H())
	}
	if c.Opaque() {
		line := []byte{c.R(), c.G(), c.B(), c.A()}
		for y := int(cl.Y0); y < int(cl.Y1); y++ {
			row := b.RGBA[y*b.Stride+int(cl.X0)*4 : y*b.Stride+int(cl.X1)*4]
			for i := range row[:4] {
				row[i] = line[i]
			}
			for n := 4; n < len(row); n *= 2 {
				copy(row[n:], row[:n])
			}
		}
		return
	}
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		rowBase := y*b.Stride + int(cl.X0)*4
		row := b.RGBA[rowBase : rowBase+int(cl.X1-cl.X0)*4]
		o := 0
		for x := int(cl.X0); x < int(cl.X1); x++ {
			p := row[o : o+4 : o+4]
			dst := Color(uint32(p[0])<<24 | uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3]))
			out := BlendOver(dst, c)
			p[0] = byte(out >> 24)
			p[1] = byte(out >> 16)
			p[2] = byte(out >> 8)
			p[3] = byte(out)
			o += 4
		}
	}
}

func (b *Bitmap) BlitCopy(src *Bitmap, dstOrigin Point, srcRect, clip Rect, writes *int64) {
	if src == nil || src.Empty() {
		return
	}
	dr := RectAt(dstOrigin, srcRect.Size())
	reachable := RectAt(
		dstOrigin.Translate(-srcRect.X0, -srcRect.Y0),
		Size{W: int32(src.W), H: int32(src.H)},
	)
	dr = dr.Intersection(clip).Intersection(b.Bounds()).Intersection(reachable)
	if dr.Empty() {
		return
	}
	if writes != nil {
		*writes += int64(dr.W()) * int64(dr.H())
	}
	rowBytes := int(dr.W()) * 4
	srcXBytes := (int(srcRect.X0) + (int(dr.X0) - int(dstOrigin.X))) * 4
	dstXBytes := int(dr.X0) * 4
	sy := int(srcRect.Y0) + (int(dr.Y0) - int(dstOrigin.Y))
	for y := int(dr.Y0); y < int(dr.Y1); y++ {
		dOff := y*b.Stride + dstXBytes
		sOff := sy*src.Stride + srcXBytes
		copy(b.RGBA[dOff:dOff+rowBytes], src.RGBA[sOff:sOff+rowBytes])
		sy++
	}
}

func (b *Bitmap) BlitOver(src *Bitmap, dstOrigin Point, srcRect, clip Rect, writes *int64) {
	if src == nil || src.Empty() {
		return
	}
	dr := RectAt(dstOrigin, srcRect.Size())
	reachable := RectAt(
		dstOrigin.Translate(-srcRect.X0, -srcRect.Y0),
		Size{W: int32(src.W), H: int32(src.H)},
	)
	dr = dr.Intersection(clip).Intersection(b.Bounds()).Intersection(reachable)
	if dr.Empty() {
		return
	}
	if writes != nil {
		*writes += int64(dr.W()) * int64(dr.H())
	}
	for y := int(dr.Y0); y < int(dr.Y1); y++ {
		sy := int(srcRect.Y0) + (y - int(dstOrigin.Y))
		sx := int(srcRect.X0) + (int(dr.X0) - int(dstOrigin.X))
		drow := b.RGBA[y*b.Stride+int(dr.X0)*4 : y*b.Stride+int(dr.X1)*4]
		srow := src.RGBA[sy*src.Stride+sx*4 : sy*src.Stride+sx*4+len(drow)]
		for x := 0; x < len(drow); x += 4 {
			sa := srow[x+3]
			switch {
			case sa == 0:
				continue
			case sa == 255:
				drow[x], drow[x+1], drow[x+2], drow[x+3] = srow[x], srow[x+1], srow[x+2], srow[x+3]
			default:
				dst := Color(uint32(drow[x])<<24 | uint32(drow[x+1])<<16 | uint32(drow[x+2])<<8 | uint32(drow[x+3]))
				out := BlendOver(dst, Color(uint32(srow[x])<<24|uint32(srow[x+1])<<16|uint32(srow[x+2])<<8|uint32(sa)))
				drow[x] = byte(out >> 24)
				drow[x+1] = byte(out >> 16)
				drow[x+2] = byte(out >> 8)
				drow[x+3] = byte(out)
			}
		}
	}
}
