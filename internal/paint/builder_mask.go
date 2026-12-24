package paint

import (
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

const maxMaskSurfaceDim = 2048

func (b *Builder) resolveMaskImage(obj *layout.Object, clipRect frame.Rect) image.Image {
	if obj == nil || obj.Style == nil || clipRect.Empty() {
		return nil
	}
	s := obj.Style
	dw, dh := int(clipRect.W()), int(clipRect.H())
	if dw <= 0 || dh <= 0 {
		return nil
	}
	if dw > maxMaskSurfaceDim {
		dw = maxMaskSurfaceDim
	}
	if dh > maxMaskSurfaceDim {
		dh = maxMaskSurfaceDim
	}

	var src image.Image
	isGrad := false
	if m, ok := obj.MaskImage.(image.Image); ok && m != nil {
		if mb := m.Bounds(); mb.Dx() > 0 && mb.Dy() > 0 {
			src = m
		}
	}
	if src == nil && s.Rare != nil {
		if !s.Rare.MaskGradient.Empty() {
			tw, th := resolveMaskTileSize(s.MaskSize, dw, dh, dw, dh, b.scale)
			src = b.rasterLinearMaskGradient(&s.Rare.MaskGradient, tw, th)
			isGrad = true
		} else if !s.Rare.MaskRadialGradient.Empty() {
			tw, th := resolveMaskTileSize(s.MaskSize, dw, dh, dw, dh, b.scale)
			src = b.rasterRadialMaskGradient(&s.Rare.MaskRadialGradient, tw, th)
			isGrad = true
		}
		if src == nil && s.Rare.ClipPath != "" {
			if m := rasterClipPathMask(s.Rare.ClipPath, dw, dh, b.scale); m != nil {
				return m
			}
		}
	}
	if src == nil {
		return nil
	}

	hasLayout := s.MaskSize != "" || s.MaskPosition != "" || s.MaskRepeat != ""
	if !hasLayout {
		return src
	}

	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	tw, th := sw, sh
	if !isGrad {
		tw, th = resolveMaskTileSize(s.MaskSize, dw, dh, sw, sh, b.scale)
	}
	if tw <= 0 || th <= 0 {
		return nil
	}

	ox, oy := resolveMaskPosition(s.MaskPosition, dw, dh, tw, th, b.scale)
	repX, repY := parseMaskRepeat(s.MaskRepeat)
	if tw == dw && th == dh && ox == 0 && oy == 0 {
		return src
	}

	srcRGBA := toMaskRGBA(src)
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xs := maskTileOffsets(ox, tw, dw, repX)
	ys := maskTileOffsets(oy, th, dh, repY)
	for _, ty := range ys {
		for _, tx := range xs {
			blitMaskTile(out, srcRGBA, tx, ty, tw, th)
		}
	}
	return out
}

func (b *Builder) rasterLinearMaskGradient(g *style.Gradient, w, h int) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	r := frame.Rect4(0, 0, int32(w), int32(h))
	bm := frame.NewBitmap(w, h)
	lg := gradient(*g, gradientLineLength(g.Angle, float32(w), float32(h)), 1)
	bm.FillLinearGradient(r, frame.Corners{}, lg, nil)
	return bitmapToRGBA(bm)
}

func (b *Builder) rasterRadialMaskGradient(g *style.RadialGradient, w, h int) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	r := frame.Rect4(0, 0, int32(w), int32(h))
	bm := frame.NewBitmap(w, h)
	rx, ry, cx, cy := radialRadii(*g, float32(w), float32(h))
	rg := radialGradient(*g, rx, ry, cx, cy, 1)
	bm.FillRadialGradient(r, frame.Corners{}, rg, nil)
	return bitmapToRGBA(bm)
}

func bitmapToRGBA(bm *frame.Bitmap) *image.RGBA {
	w, h := int(bm.W), int(bm.H)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := bm.At(x, y)
			off := y*out.Stride + x*4
			out.Pix[off] = c.R()
			out.Pix[off+1] = c.G()
			out.Pix[off+2] = c.B()
			out.Pix[off+3] = c.A()
		}
	}
	return out
}

func toMaskRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	sb := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, sb.Dx(), sb.Dy()))
	draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
	return dst
}

func resolveMaskTileSize(raw string, dw, dh, sw, sh int, scale float32) (int, int) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" || raw == "auto" {
		if sw > 0 && sh > 0 {
			return sw, sh
		}
		return dw, dh
	}
	if raw == "contain" || raw == "cover" {
		if sw <= 0 || sh <= 0 {
			return dw, dh
		}
		rx := float64(dw) / float64(sw)
		ry := float64(dh) / float64(sh)
		ratio := rx
		if (raw == "contain" && ry < rx) || (raw == "cover" && ry > rx) {
			ratio = ry
		}
		tw := int(math.Round(float64(sw) * ratio))
		th := int(math.Round(float64(sh) * ratio))
		if tw < 1 {
			tw = 1
		}
		if th < 1 {
			th = 1
		}
		return tw, th
	}
	parts := strings.Fields(raw)
	wVal, wAuto := parseMaskLength(parts[0], dw, scale)
	hVal, hAuto := 0, true
	if len(parts) > 1 {
		hVal, hAuto = parseMaskLength(parts[1], dh, scale)
	}
	switch {
	case !wAuto && !hAuto:
		return clampMaskDim(wVal), clampMaskDim(hVal)
	case !wAuto && hAuto:
		tw := clampMaskDim(wVal)
		th := dh
		if sw > 0 && sh > 0 {
			th = clampMaskDim(int(math.Round(float64(tw) * float64(sh) / float64(sw))))
		}
		return tw, th
	case wAuto && !hAuto:
		th := clampMaskDim(hVal)
		tw := dw
		if sw > 0 && sh > 0 {
			tw = clampMaskDim(int(math.Round(float64(th) * float64(sw) / float64(sh))))
		}
		return tw, th
	default:
		return sw, sh
	}
}

func clampMaskDim(v int) int {
	if v < 1 {
		return 1
	}
	if v > maxMaskSurfaceDim {
		return maxMaskSurfaceDim
	}
	return v
}

func parseMaskLength(tok string, ref int, scale float32) (int, bool) {
	if tok == "" || tok == "auto" {
		return 0, true
	}
	if strings.HasSuffix(tok, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64); err == nil {
			return int(math.Round(f * float64(ref) / 100.0)), false
		}
	}
	if strings.HasSuffix(tok, "px") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "px"), 64); err == nil {
			return int(math.Round(f * float64(scale))), false
		}
	}
	if f, err := strconv.ParseFloat(tok, 64); err == nil {
		return int(math.Round(f * float64(scale))), false
	}
	return 0, true
}

func resolveMaskPosition(raw string, dw, dh, tw, th int, scale float32) (int, int) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0, 0
	}
	parts := strings.Fields(raw)
	xTok, yTok := "0%", "0%"
	if len(parts) == 1 {
		switch parts[0] {
		case "top", "bottom":
			xTok, yTok = "center", parts[0]
		case "left", "right":
			xTok, yTok = parts[0], "center"
		case "center":
			xTok, yTok = "center", "center"
		default:
			xTok, yTok = parts[0], "center"
		}
	} else if len(parts) >= 2 {
		xTok, yTok = parts[0], parts[1]
		if (xTok == "top" || xTok == "bottom") && (yTok == "left" || yTok == "right" || yTok == "center") {
			xTok, yTok = yTok, xTok
		}
	}
	return resolveMaskAxisPos(xTok, dw, tw, scale), resolveMaskAxisPos(yTok, dh, th, scale)
}

func resolveMaskAxisPos(tok string, box, tile int, scale float32) int {
	switch tok {
	case "left", "top":
		return 0
	case "center":
		return (box - tile) / 2
	case "right", "bottom":
		return box - tile
	}
	if strings.HasSuffix(tok, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64); err == nil {
			return int(math.Round(float64(box-tile) * f / 100.0))
		}
	}
	if v, auto := parseMaskLength(tok, box, scale); !auto {
		return v
	}
	return 0
}

func parseMaskRepeat(raw string) (bool, bool) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	switch raw {
	case "", "repeat":
		return true, true
	case "no-repeat":
		return false, false
	case "repeat-x":
		return true, false
	case "repeat-y":
		return false, true
	}
	parts := strings.Fields(raw)
	if len(parts) >= 2 {
		return parts[0] != "no-repeat", parts[1] != "no-repeat"
	}
	return true, true
}

func maskTileOffsets(origin, tile, span int, repeat bool) []int {
	if !repeat || tile <= 0 {
		return []int{origin}
	}
	start := origin
	for start > 0 {
		start -= tile
	}
	var out []int
	for pos := start; pos < span; pos += tile {
		out = append(out, pos)
	}
	return out
}

func blitMaskTile(dst, src *image.RGBA, ox, oy, tw, th int) {
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw <= 0 || sh <= 0 || tw <= 0 || th <= 0 {
		return
	}
	y0 := oy
	if y0 < 0 {
		y0 = 0
	}
	y1 := oy + th
	if y1 > dh {
		y1 = dh
	}
	x0 := ox
	if x0 < 0 {
		x0 = 0
	}
	x1 := ox + tw
	if x1 > dw {
		x1 = dw
	}
	for y := y0; y < y1; y++ {
		sy := (y - oy) * sh / th
		if sy >= sh {
			sy = sh - 1
		}
		for x := x0; x < x1; x++ {
			sx := (x - ox) * sw / tw
			if sx >= sw {
				sx = sw - 1
			}
			si := sy*src.Stride + sx*4
			di := y*dst.Stride + x*4
			sa := src.Pix[si+3]
			if sa > dst.Pix[di+3] {
				dst.Pix[di] = src.Pix[si]
				dst.Pix[di+1] = src.Pix[si+1]
				dst.Pix[di+2] = src.Pix[si+2]
				dst.Pix[di+3] = sa
			}
		}
	}
}

func rasterClipPathMask(expr string, w, h int, scale float32) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	lower := strings.ToLower(strings.TrimSpace(expr))
	switch {
	case strings.HasPrefix(lower, "inset("):
		return rasterClipPathInset(expr, w, h, scale)
	case strings.HasPrefix(lower, "polygon("):
		return rasterClipPathPolygon(expr, w, h, scale)
	default:
		return nil
	}
}

func rasterClipPathInset(expr string, w, h int, scale float32) *image.RGBA {
	lower := strings.ToLower(strings.TrimSpace(expr))
	idx := strings.Index(lower, "inset(")
	if idx < 0 {
		return nil
	}
	rest := expr[idx+len("inset("):]
	end := strings.LastIndex(rest, ")")
	if end < 0 {
		return nil
	}
	body := strings.TrimSpace(rest[:end])
	if roundIdx := strings.Index(strings.ToLower(body), "round"); roundIdx >= 0 {
		body = strings.TrimSpace(body[:roundIdx])
	}
	fields := strings.Fields(body)
	if len(fields) == 0 {
		return nil
	}
	parseLen := func(tok string, dim float64) (float64, bool) {
		tok = strings.TrimSpace(tok)
		if strings.HasSuffix(tok, "%") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
			if err != nil {
				return 0, false
			}
			return v * dim / 100.0, true
		}
		if strings.HasSuffix(tok, "px") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "px"), 64)
			if err != nil {
				return 0, false
			}
			return v * float64(scale), true
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return 0, false
		}
		return v * float64(scale), true
	}
	topV, ok := parseLen(fields[0], float64(h))
	if !ok {
		return nil
	}
	rightV, ok := parseLen(fields[minInt(1, len(fields)-1)], float64(w))
	if !ok {
		return nil
	}
	bottomV, ok := parseLen(fields[minInt(2, len(fields)-1)], float64(h))
	if !ok {
		return nil
	}
	leftV, ok := parseLen(fields[minInt(3, len(fields)-1)], float64(w))
	if !ok {
		return nil
	}
	x0 := int(math.Floor(leftV))
	y0 := int(math.Floor(topV))
	x1 := int(math.Ceil(float64(w) - rightV))
	y1 := int(math.Ceil(float64(h) - bottomV))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > w {
		x1 = w
	}
	if y1 > h {
		y1 = h
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if x1 <= x0 || y1 <= y0 {
		return out
	}
	for y := y0; y < y1; y++ {
		rowOff := y * out.Stride
		for x := x0; x < x1; x++ {
			p := rowOff + x*4
			out.Pix[p] = 255
			out.Pix[p+1] = 255
			out.Pix[p+2] = 255
			out.Pix[p+3] = 255
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func rasterClipPathPolygon(expr string, w, h int, scale float32) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	lower := strings.ToLower(strings.TrimSpace(expr))
	idx := strings.Index(lower, "polygon(")
	if idx < 0 {
		return nil
	}
	rest := expr[idx+len("polygon("):]
	end := strings.LastIndex(rest, ")")
	if end < 0 {
		return nil
	}
	parts := strings.Split(rest[:end], ",")
	type pt struct{ x, y float64 }
	pts := make([]pt, 0, len(parts))
	parseCoord := func(tok string, dim float64) (float64, bool) {
		tok = strings.TrimSpace(tok)
		if strings.HasSuffix(tok, "%") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
			if err != nil {
				return 0, false
			}
			return v * dim / 100.0, true
		}
		if strings.HasSuffix(tok, "px") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "px"), 64)
			if err != nil {
				return 0, false
			}
			return v * float64(scale), true
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return 0, false
		}
		return v * float64(scale), true
	}
	for _, raw := range parts {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 2 {
			continue
		}
		x, okX := parseCoord(fields[0], float64(w))
		y, okY := parseCoord(fields[1], float64(h))
		if okX && okY {
			pts = append(pts, pt{x, y})
		}
	}
	if len(pts) < 3 {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	n := len(pts)
	for y := 0; y < h; y++ {
		fy := float64(y) + 0.5
		var xs []float64
		for i := 0; i < n; i++ {
			a, b := pts[i], pts[(i+1)%n]
			if (a.y <= fy && b.y > fy) || (b.y <= fy && a.y > fy) {
				x := a.x + (fy-a.y)*(b.x-a.x)/(b.y-a.y)
				xs = append(xs, x)
			}
		}
		if len(xs) < 2 {
			continue
		}
		for i := 1; i < len(xs); i++ {
			for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
				xs[j], xs[j-1] = xs[j-1], xs[j]
			}
		}
		rowOff := y * out.Stride
		for i := 0; i+1 < len(xs); i += 2 {
			x0 := int(math.Floor(xs[i]))
			x1 := int(math.Ceil(xs[i+1]))
			if x0 < 0 {
				x0 = 0
			}
			if x1 > w {
				x1 = w
			}
			for x := x0; x < x1; x++ {
				p := rowOff + x*4
				out.Pix[p] = 255
				out.Pix[p+1] = 255
				out.Pix[p+2] = 255
				out.Pix[p+3] = 255
			}
		}
	}
	return out
}
