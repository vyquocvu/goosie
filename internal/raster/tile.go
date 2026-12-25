package raster

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
	"strconv"
	"strings"
	"sync"
)

var ErrNilDestination = errors.New("raster: nil tile destination")

func RasterizeTile(dl *paint.LayerDL, bounds frame.Rect, out *frame.Bitmap, f *Fonts, g *GlyphAtlas, bg frame.Color) error {
	return rasterizeTile(dl, bounds, out, f, g, bg, nil)
}

func rasterizeTile(dl *paint.LayerDL, bounds frame.Rect, out *frame.Bitmap, f *Fonts, g *GlyphAtlas, bg frame.Color, scratch *frame.BitmapPool) error {
	if out == nil {
		return ErrNilDestination
	}
	if out.Empty() {
		return fmt.Errorf("raster: tile buffer has no pixels for %v", bounds)
	}
	if bg.Opaque() {
		out.FillRect(out.Bounds(), bg, nil)
	} else {
		out.Reset()
	}
	if dl == nil || dl.Len() == 0 {
		return nil
	}
	b := bounds.Canon()
	dx, dy := -b.X0, -b.Y0
	clip := out.Bounds()
	for i := 0; i < dl.Len(); i++ {
		if grp, ok := dl.GroupAt(i); ok {
			if err := compositeGroup(dl, grp, b, out, dx, dy, clip, f, g, scratch, nil); err != nil {
				return err
			}
			i = grp.End - 1
			continue
		}
		if !dl.CachedIntersects(i, b) {
			continue
		}
		if err := drawCommand(out, dl, i, dx, dy, clip, f, g, nil); err != nil {
			return err
		}
	}
	return nil
}

func compositeGroup(dl *paint.LayerDL, grp paint.Group, tile frame.Rect, dst *frame.Bitmap, dx, dy int32, clip frame.Rect, f *Fonts, g *GlyphAtlas, pool *frame.BitmapPool, ink *frame.Rect) error {
	if !grp.Bounds.Intersects(tile) {
		return nil
	}
	sc, pooled := acquireScratch(dst, pool)
	if pooled {
		defer pool.Release(sc)
	}
	sc.Reset()
	scClip := sc.Bounds()
	var wrote frame.Rect
	for i := grp.Start; i < grp.End; i++ {
		if i > grp.Start {
			if child, ok := dl.GroupAt(i); ok {
				if err := compositeGroup(dl, child, tile, sc, dx, dy, scClip, f, g, pool, &wrote); err != nil {
					return err
				}
				i = child.End - 1
				continue
			}
		}
		if !dl.CachedIntersects(i, tile) {
			continue
		}
		if err := drawCommand(sc, dl, i, dx, dy, scClip, f, g, &wrote); err != nil {
			return err
		}
	}
	if wrote.Empty() {
		return nil
	}
	r := wrote.Intersection(scClip)
	if r.Empty() {
		return nil
	}
	fadeRect(sc, grp.OwnOpacity, r)
	dst.BlitOver(sc, frame.Point{X: r.X0, Y: r.Y0}, r, clip, nil)
	if ink != nil {
		*ink = ink.Union(r)
	}
	return nil
}

func acquireScratch(dst *frame.Bitmap, pool *frame.BitmapPool) (*frame.Bitmap, bool) {
	if pool != nil && pool.Size() == dst.Size() {
		return pool.Acquire(), true
	}
	return frame.NewBitmap(dst.W, dst.H), false
}

type fadeScale [256]byte

func newFadeScale(o float32) fadeScale {
	var t fadeScale
	for i := range t {
		t[i] = byte(float32(i) * o)
	}
	return t
}

func fadeRect(b *frame.Bitmap, o float32, r frame.Rect) {
	if o >= 1 {
		return
	}
	if o <= 0 {
		b.FillRect(r, frame.TransparentBlack, nil)
		return
	}
	t := newFadeScale(o)
	x0, x1 := int(r.X0), int(r.X1)
	for y := int(r.Y0); y < int(r.Y1); y++ {
		base := y * b.Stride
		row := b.RGBA[base+x0*4 : base+x1*4]
		for i, v := range row {
			row[i] = t[v]
		}
	}
}

func drawCommand(dst *frame.Bitmap, dl *paint.LayerDL, i int, dx, dy int32, tileClip frame.Rect, f *Fonts, g *GlyphAtlas, ink *frame.Rect) error {
	c := dl.At(i)
	cmdClip := tileClip
	if !c.Clip.Empty() {
		cmdClip = tileClip.Intersection(c.Clip.Translate(dx, dy))
		if cmdClip.Empty() {
			return nil
		}
	}
	if ink != nil && c.Kind != paint.CmdText {
		*ink = ink.Union(c.Rect.Translate(dx, dy).Canon())
	}
	if c.Blend != "" && c.Blend != "normal" {
		return drawBlendedCommand(dst, dl, i, &c, dx, dy, cmdClip, f, g)
	}
	if c.Filter != "" && c.Filter != "none" {
		if funcs := parseFilterSpecs(c.Filter); len(funcs) > 0 {
			return drawFilteredCommand(dst, &c, funcs, dx, dy, cmdClip, f, g, ink)
		}
	}
	return drawCommandBody(dst, dl, i, dx, dy, cmdClip, f, g, ink)
}

func drawBlendedCommand(dst *frame.Bitmap, dl *paint.LayerDL, i int, c *paint.DisplayCmd, dx, dy int32, cmdClip frame.Rect, f *Fonts, g *GlyphAtlas) error {
	scratch := borrowScratchBitmap(dst.W, dst.H)
	defer releaseScratchBitmap(scratch)
	if c.Filter != "" && c.Filter != "none" {
		if funcs := parseFilterSpecs(c.Filter); len(funcs) > 0 {
			if err := drawFilteredCommand(scratch, c, funcs, dx, dy, cmdClip, f, g, nil); err != nil {
				return err
			}
		} else if err := drawCommandBody(scratch, dl, i, dx, dy, cmdClip, f, g, nil); err != nil {
			return err
		}
	} else if err := drawCommandBody(scratch, dl, i, dx, dy, cmdClip, f, g, nil); err != nil {
		return err
	}
	for y := 0; y < dst.H; y++ {
		srcRow := scratch.RGBA[y*scratch.Stride:]
		dstRow := dst.RGBA[y*dst.Stride:]
		for x := 0; x < dst.W; x++ {
			o := x * 4
			sa := srcRow[o+3]
			if sa == 0 {
				continue
			}
			src := frame.Color(uint32(srcRow[o])<<24 | uint32(srcRow[o+1])<<16 | uint32(srcRow[o+2])<<8 | uint32(sa))
			dstc := frame.Color(uint32(dstRow[o])<<24 | uint32(dstRow[o+1])<<16 | uint32(dstRow[o+2])<<8 | uint32(dstRow[o+3]))
			outc := frame.BlendWith(dstc, src, c.Blend)
			dstRow[o] = byte(outc >> 24)
			dstRow[o+1] = byte(outc >> 16)
			dstRow[o+2] = byte(outc >> 8)
			dstRow[o+3] = byte(outc)
		}
	}
	return nil
}

func drawCommandBody(dst *frame.Bitmap, dl *paint.LayerDL, i int, dx, dy int32, cmdClip frame.Rect, f *Fonts, g *GlyphAtlas, ink *frame.Rect) error {
	c := dl.At(i)
	switch c.Kind {
	case paint.CmdFill:
		rect := c.Rect.Translate(dx, dy)
		if !c.Clip.Empty() {
			rect = rect.Intersection(cmdClip)
			if rect.Empty() {
				return nil
			}
		}
		if c.Ring != nil {
			clip := cmdClip
			if clip.Empty() {
				clip = dst.Bounds()
			}
			dst.FillRing(c.Ring.Translate(dx, dy), clip, applyOpacity(c.Color, c.Opacity), nil)
		} else if c.Mask != nil {
			drawMaskedFill(dst, c.Rect.Translate(dx, dy), applyOpacity(c.Color, c.Opacity), c.Mask, cmdClip)
		} else if c.Radius.Empty() {
			dst.FillRect(rect, applyOpacity(c.Color, c.Opacity), nil)
		} else {
			dst.FillRounded(rect, c.Radius, applyOpacity(c.Color, c.Opacity), nil)
		}
	case paint.CmdBorder:
		drawBorder(dst, &c, dx, dy, cmdClip)
	case paint.CmdText:
		return drawText(dst, &c, dx, dy, cmdClip, f, g, ink)
	case paint.CmdImage:
		drawImage(dst, &c, dx, dy, cmdClip)
	case paint.CmdGradient:
		if c.Ring != nil {
			clip := cmdClip
			if clip.Empty() {
				clip = dst.Bounds()
			}
			dst.FillLinearGradientRing(c.Rect.Translate(dx, dy), clip, c.Gradient, nil, c.Ring.Translate(dx, dy))
		} else if c.Mask != nil {
			drawMaskedGradient(dst, c.Rect.Translate(dx, dy), c.Radius, &c.Gradient, nil, c.Mask, cmdClip)
		} else {
			dst.FillLinearGradient(c.Rect.Translate(dx, dy), c.Radius, c.Gradient, nil)
		}
	case paint.CmdRadialGradient:
		if c.Ring != nil {
			clip := cmdClip
			if clip.Empty() {
				clip = dst.Bounds()
			}
			dst.FillRadialGradientRing(c.Rect.Translate(dx, dy), clip, c.RadialGradient, nil, c.Ring.Translate(dx, dy))
		} else if c.Mask != nil {
			drawMaskedGradient(dst, c.Rect.Translate(dx, dy), c.Radius, nil, &c.RadialGradient, c.Mask, cmdClip)
		} else {
			dst.FillRadialGradient(c.Rect.Translate(dx, dy), c.Radius, c.RadialGradient, nil)
		}
	}
	return nil
}

func drawMaskedGradient(out *frame.Bitmap, dst frame.Rect, radius frame.Corners, lg *frame.LinearGradient, rg *frame.RadialGradient, mask image.Image, clip frame.Rect) {
	mb := mask.Bounds()
	mw, mh := mb.Dx(), mb.Dy()
	if mw <= 0 || mh <= 0 || dst.Empty() {
		return
	}
	cl := dst.Intersection(clip).Intersection(out.Bounds())
	if cl.Empty() {
		return
	}
	dw, dh := dst.W(), dst.H()
	if dw <= 0 || dh <= 0 {
		return
	}
	rgba, ok := mask.(*image.RGBA)
	if !ok {
		tmp := image.NewRGBA(image.Rect(0, 0, mw, mh))
		draw.Draw(tmp, tmp.Bounds(), mask, mb.Min, draw.Src)
		rgba = tmp
	}
	useAlpha := false
	for i, n := 0, len(rgba.Pix)/4; i < n && i < 2048; i++ {
		if rgba.Pix[i*4+3] < 250 {
			useAlpha = true
			break
		}
	}
	cw, ch := int(cl.W()), int(cl.H())
	tmp := borrowScratchBitmap(cw, ch)
	defer releaseScratchBitmap(tmp)
	localRect := dst.Translate(-cl.X0, -cl.Y0)
	if lg != nil {
		tmp.FillLinearGradient(localRect, radius, *lg, nil)
	} else if rg != nil {
		tmp.FillRadialGradient(localRect, radius, *rg, nil)
	}
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		my := (y - int(dst.Y0)) * mh / int(dh)
		if my < 0 {
			my = 0
		} else if my >= mh {
			my = mh - 1
		}
		rowBase := y*out.Stride + int(cl.X0)*4
		row := out.RGBA[rowBase : rowBase+int(cl.X1-cl.X0)*4]
		tmpRow := tmp.RGBA[(y-int(cl.Y0))*tmp.Stride:]
		o := 0
		for x := int(cl.X0); x < int(cl.X1); x++ {
			mx := (x - int(dst.X0)) * mw / int(dw)
			if mx < 0 {
				mx = 0
			} else if mx >= mw {
				mx = mw - 1
			}
			off := (my+mb.Min.Y)*rgba.Stride + (mx+mb.Min.X)*4
			var ma uint32
			if useAlpha {
				ma = uint32(rgba.Pix[off+3])
			} else {
				ma = (uint32(rgba.Pix[off])*2126 + uint32(rgba.Pix[off+1])*7152 + uint32(rgba.Pix[off+2])*722) / 10000
			}
			if ma == 0 {
				o += 4
				continue
			}
			sp := tmpRow[o : o+4 : o+4]
			sa := uint32(sp[3])
			if sa == 0 {
				o += 4
				continue
			}
			src := frame.Color(uint32(sp[0])*ma/255<<24 | uint32(sp[1])*ma/255<<16 | uint32(sp[2])*ma/255<<8 | sa*ma/255)
			dp := row[o : o+4 : o+4]
			dstc := frame.Color(uint32(dp[0])<<24 | uint32(dp[1])<<16 | uint32(dp[2])<<8 | uint32(dp[3]))
			outc := frame.BlendOver(dstc, src)
			dp[0] = byte(outc >> 24)
			dp[1] = byte(outc >> 16)
			dp[2] = byte(outc >> 8)
			dp[3] = byte(outc)
			o += 4
		}
	}
}

func drawMaskedFill(out *frame.Bitmap, dst frame.Rect, color frame.Color, mask image.Image, clip frame.Rect) {
	mb := mask.Bounds()
	mw, mh := mb.Dx(), mb.Dy()
	if mw <= 0 || mh <= 0 || dst.Empty() {
		return
	}
	rgba, ok := mask.(*image.RGBA)
	if !ok {
		tmp := image.NewRGBA(image.Rect(0, 0, mw, mh))
		draw.Draw(tmp, tmp.Bounds(), mask, mb.Min, draw.Src)
		rgba = tmp
	}
	useAlpha := false
	for i, n := 0, len(rgba.Pix)/4; i < n && i < 2048; i++ {
		if rgba.Pix[i*4+3] < 250 {
			useAlpha = true
			break
		}
	}
	cl := dst.Intersection(clip).Intersection(out.Bounds())
	if cl.Empty() {
		return
	}
	dw, dh := dst.W(), dst.H()
	if dw <= 0 || dh <= 0 {
		return
	}
	cr, cg, cb, ca := uint32(color.R()), uint32(color.G()), uint32(color.B()), uint32(color.A())
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		my := (y - int(dst.Y0)) * mh / int(dh)
		if my < 0 {
			my = 0
		} else if my >= mh {
			my = mh - 1
		}
		rowBase := y*out.Stride + int(cl.X0)*4
		row := out.RGBA[rowBase : rowBase+int(cl.X1-cl.X0)*4]
		o := 0
		for x := int(cl.X0); x < int(cl.X1); x++ {
			mx := (x - int(dst.X0)) * mw / int(dw)
			if mx < 0 {
				mx = 0
			} else if mx >= mw {
				mx = mw - 1
			}
			off := (my+mb.Min.Y)*rgba.Stride + (mx+mb.Min.X)*4
			var ma uint32
			if useAlpha {
				ma = uint32(rgba.Pix[off+3])
			} else {
				ma = (uint32(rgba.Pix[off])*2126 + uint32(rgba.Pix[off+1])*7152 + uint32(rgba.Pix[off+2])*722) / 10000
			}
			if ma == 0 {
				o += 4
				continue
			}
			p := row[o : o+4 : o+4]
			dstc := frame.Color(uint32(p[0])<<24 | uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3]))
			src := frame.Color(cr*ma/255<<24 | cg*ma/255<<16 | cb*ma/255<<8 | ca*ma/255)
			outc := frame.BlendOver(dstc, src)
			p[0] = byte(outc >> 24)
			p[1] = byte(outc >> 16)
			p[2] = byte(outc >> 8)
			p[3] = byte(outc)
			o += 4
		}
	}
}

func applyOpacity(c frame.Color, opacity float32) frame.Color {
	if opacity == 0 || opacity >= 1 {
		return c
	}
	if opacity < 0 {
		return frame.TransparentBlack
	}
	scale := func(v uint8) uint32 { return uint32(float32(v) * opacity) }
	return frame.Color(scale(c.R())<<24 | scale(c.G())<<16 | scale(c.B())<<8 | scale(c.A()))
}

func drawBorder(out *frame.Bitmap, c *paint.DisplayCmd, dx, dy int32, clip frame.Rect) {
	type side struct {
		spec paint.SideSpec
		box  frame.Rect
		idx  int
	}
	r := c.Rect.Translate(dx, dy).Canon()
	w, h := r.W(), r.H()
	widths := [4]int32{
		clampW(c.Border.Top.Width, h),
		clampW(c.Border.Right.Width, w),
		clampW(c.Border.Bottom.Width, h),
		clampW(c.Border.Left.Width, w),
	}
	if !c.Radius.Empty() {
		drawRoundedBorder(out, c, r, widths)
		return
	}
	sides := [4]side{
		{c.Border.Top, frame.Rect4(r.X0, r.Y0, r.X1, r.Y0+widths[0]), 0},
		{c.Border.Bottom, frame.Rect4(r.X0, r.Y1-widths[2], r.X1, r.Y1), 2},
		{c.Border.Left, frame.Rect4(r.X0, r.Y0, r.X0+widths[3], r.Y1), 3},
		{c.Border.Right, frame.Rect4(r.X1-widths[1], r.Y0, r.X1, r.Y1), 1},
	}
	for _, s := range sides {
		if s.spec.Width <= 0 || s.box.Empty() || s.spec.Color.A() == 0 {
			continue
		}
		box := s.box
		if !clip.Empty() {
			box = box.Intersection(clip)
		}
		if box.Empty() {
			continue
		}
		if s.spec.Style == paint.BorderStyleRidge || s.spec.Style == paint.BorderStyleGroove {
			outerWidth := (widths[s.idx] + 1) / 2
			outerColor, innerColor := splitBorderColors(s.spec, s.idx, c.Opacity)
			outerBox, innerBox := splitSideRect(box, int32(s.idx), outerWidth)
			if !outerBox.Empty() && outerColor.A() != 0 {
				out.FillRect(outerBox, outerColor, nil)
			}
			if !innerBox.Empty() && innerColor.A() != 0 {
				out.FillRect(innerBox, innerColor, nil)
			}
			continue
		}
		if s.spec.Style == paint.BorderStyleDouble && widths[s.idx] >= 3 {
			w := widths[s.idx]
			band := w / 3
			if band < 1 {
				band = 1
			}
			colour := borderEdgeColor(s.spec, s.idx, c.Opacity)
			if colour.A() != 0 {
				switch s.idx {
				case 0:
					out.FillRect(frame.Rect4(box.X0, box.Y0, box.X1, box.Y0+band), colour, nil)
					out.FillRect(frame.Rect4(box.X0, box.Y0+w-band, box.X1, box.Y0+w), colour, nil)
				case 2:
					out.FillRect(frame.Rect4(box.X0, box.Y1-w, box.X1, box.Y1-w+band), colour, nil)
					out.FillRect(frame.Rect4(box.X0, box.Y1-band, box.X1, box.Y1), colour, nil)
				case 3:
					out.FillRect(frame.Rect4(box.X0, box.Y0, box.X0+band, box.Y1), colour, nil)
					out.FillRect(frame.Rect4(box.X0+w-band, box.Y0, box.X0+w, box.Y1), colour, nil)
				case 1:
					out.FillRect(frame.Rect4(box.X1-w, box.Y0, box.X1-w+band, box.Y1), colour, nil)
					out.FillRect(frame.Rect4(box.X1-band, box.Y0, box.X1, box.Y1), colour, nil)
				}
			}
			continue
		}
		colour := borderEdgeColor(s.spec, s.idx, c.Opacity)
		if colour.A() != 0 {
			out.FillRect(box, colour, nil)
		}
	}
}

func drawRoundedPatternBorder(out *frame.Bitmap, r frame.Rect, radius frame.Corners, specs [4]paint.SideSpec, widths [4]int32, colours [4]frame.Color) {
	cl := r.Intersection(out.Bounds())
	if cl.Empty() {
		return
	}
	tmp := borrowScratchBitmap(int(cl.W()), int(cl.H()))
	defer releaseScratchBitmap(tmp)
	localR := r.Translate(-cl.X0, -cl.Y0)
	tmp.StrokeRounded(localR, radius, widths[0], widths[1], widths[2], widths[3],
		colours[0], colours[1], colours[2], colours[3], nil)
	rw, rh := r.W(), r.H()
	for y := int(cl.Y0); y < int(cl.Y1); y++ {
		ly := y - int(cl.Y0)
		tmpRow := tmp.RGBA[ly*tmp.Stride:]
		outRow := out.RGBA[y*out.Stride+int(cl.X0)*4:]
		dyTop := int32(y) - r.Y0
		dyBot := r.Y1 - 1 - int32(y)
		o := 0
		for x := int(cl.X0); x < int(cl.X1); x++ {
			sp := tmpRow[o : o+4 : o+4]
			if sp[3] == 0 {
				o += 4
				continue
			}
			dxLeft := int32(x) - r.X0
			dxRight := r.X1 - 1 - int32(x)
			sideIdx := 0
			minD := dyTop
			pos := dxLeft
			if dxRight < minD {
				minD = dxRight
				sideIdx = 1
				pos = rw + dyTop
			}
			if dyBot < minD {
				minD = dyBot
				sideIdx = 2
				pos = rw + rh + dxRight
			}
			if dxLeft < minD {
				sideIdx = 3
				pos = 2*rw + rh + dyBot
			}
			st := specs[sideIdx].Style
			w := widths[sideIdx]
			if w < 1 {
				w = 1
			}
			on := true
			if st == paint.BorderStyleDashed {
				dash := w * 3
				period := w * 5
				on = (pos % period) < dash
			} else if st == paint.BorderStyleDotted {
				period := w * 2
				on = (pos % period) < w
			}
			if on {
				src := frame.Color(uint32(sp[0])<<24 | uint32(sp[1])<<16 | uint32(sp[2])<<8 | uint32(sp[3]))
				dp := outRow[o : o+4 : o+4]
				dstc := frame.Color(uint32(dp[0])<<24 | uint32(dp[1])<<16 | uint32(dp[2])<<8 | uint32(dp[3]))
				outc := frame.BlendOver(dstc, src)
				dp[0] = byte(outc >> 24)
				dp[1] = byte(outc >> 16)
				dp[2] = byte(outc >> 8)
				dp[3] = byte(outc)
			}
			o += 4
		}
	}
}

func drawRoundedBorder(out *frame.Bitmap, c *paint.DisplayCmd, r frame.Rect, widths [4]int32) {
	specs := [4]paint.SideSpec{c.Border.Top, c.Border.Right, c.Border.Bottom, c.Border.Left}
	colours := [4]frame.Color{}
	hasSplit := false
	hasDouble := false
	hasPattern := false
	for i, spec := range specs {
		colours[i] = borderEdgeColor(spec, i, c.Opacity)
		hasSplit = hasSplit || spec.Style == paint.BorderStyleRidge || spec.Style == paint.BorderStyleGroove
		hasDouble = hasDouble || spec.Style == paint.BorderStyleDouble
		hasPattern = hasPattern || spec.Style == paint.BorderStyleDashed || spec.Style == paint.BorderStyleDotted
	}
	if hasDouble && !hasSplit {
		outerW, innerW, insetW := [4]int32{}, [4]int32{}, [4]int32{}
		hasInner := false
		for i, spec := range specs {
			w := widths[i]
			if spec.Style == paint.BorderStyleDouble && w >= 3 {
				band := w / 3
				if band < 1 {
					band = 1
				}
				outerW[i] = band
				innerW[i] = band
				insetW[i] = w - band
				hasInner = true
			} else {
				outerW[i] = w
			}
		}
		out.StrokeRounded(r, c.Radius, outerW[0], outerW[1], outerW[2], outerW[3],
			colours[0], colours[1], colours[2], colours[3], nil)
		if hasInner {
			mid := frame.Rect4(r.X0+insetW[3], r.Y0+insetW[0], r.X1-insetW[1], r.Y1-insetW[2])
			midRad := c.Radius.Shrunk(insetW[0], insetW[1], insetW[2], insetW[3])
			if !mid.Empty() {
				out.StrokeRounded(mid, midRad, innerW[0], innerW[1], innerW[2], innerW[3],
					colours[0], colours[1], colours[2], colours[3], nil)
			}
		}
		return
	}
	if hasPattern && !hasSplit {
		drawRoundedPatternBorder(out, r, c.Radius, specs, widths, colours)
		return
	}
	if !hasSplit {
		out.StrokeRounded(r, c.Radius, widths[0], widths[1], widths[2], widths[3],
			colours[0], colours[1], colours[2], colours[3], nil)
		return
	}
	outerWidths := [4]int32{}
	innerWidths := [4]int32{}
	outerColours := [4]frame.Color{}
	innerColours := [4]frame.Color{}
	hasInner := false
	for i, spec := range [4]paint.SideSpec{c.Border.Top, c.Border.Right, c.Border.Bottom, c.Border.Left} {
		if spec.Style == paint.BorderStyleRidge || spec.Style == paint.BorderStyleGroove {
			outerWidths[i] = (widths[i] + 1) / 2
			innerWidths[i] = widths[i] - outerWidths[i]
			outerColours[i], innerColours[i] = splitBorderColors(spec, i, c.Opacity)
			hasInner = hasInner || innerWidths[i] > 0
		} else {
			outerWidths[i] = widths[i]
			outerColours[i] = colours[i]
		}
	}
	out.StrokeRounded(r, c.Radius, outerWidths[0], outerWidths[1], outerWidths[2], outerWidths[3],
		outerColours[0], outerColours[1], outerColours[2], outerColours[3], nil)
	if !hasInner {
		return
	}
	mid := frame.Rect4(r.X0+outerWidths[3], r.Y0+outerWidths[0], r.X1-outerWidths[1], r.Y1-outerWidths[2])
	midRadius := c.Radius.Shrunk(outerWidths[0], outerWidths[1], outerWidths[2], outerWidths[3])
	if midRadius.Empty() {
		inner := paint.DisplayCmd{
			Kind: paint.CmdBorder,
			Rect: mid,
			Border: paint.BorderSpec{
				Top:    paint.SideSpec{Width: innerWidths[0], Color: innerColours[0]},
				Right:  paint.SideSpec{Width: innerWidths[1], Color: innerColours[1]},
				Bottom: paint.SideSpec{Width: innerWidths[2], Color: innerColours[2]},
				Left:   paint.SideSpec{Width: innerWidths[3], Color: innerColours[3]},
			},
		}
		drawBorder(out, &inner, 0, 0, frame.Rect{})
		return
	}
	out.StrokeRounded(mid, midRadius, innerWidths[0], innerWidths[1], innerWidths[2], innerWidths[3],
		innerColours[0], innerColours[1], innerColours[2], innerColours[3], nil)
}

func splitSideRect(box frame.Rect, side, outerWidth int32) (frame.Rect, frame.Rect) {
	switch side {
	case 0:
		return frame.Rect4(box.X0, box.Y0, box.X1, box.Y0+outerWidth), frame.Rect4(box.X0, box.Y0+outerWidth, box.X1, box.Y1)
	case 2:
		return frame.Rect4(box.X0, box.Y1-outerWidth, box.X1, box.Y1), frame.Rect4(box.X0, box.Y0, box.X1, box.Y1-outerWidth)
	case 3:
		return frame.Rect4(box.X0, box.Y0, box.X0+outerWidth, box.Y1), frame.Rect4(box.X0+outerWidth, box.Y0, box.X1, box.Y1)
	default:
		return frame.Rect4(box.X1-outerWidth, box.Y0, box.X1, box.Y1), frame.Rect4(box.X0, box.Y0, box.X1-outerWidth, box.Y1)
	}
}

func borderEdgeColor(spec paint.SideSpec, side int, opacity float32) frame.Color {
	colour := spec.Color
	switch spec.Style {
	case paint.BorderStyleInset:
		colour = adjustBevelColor(colour, side == 0 || side == 3)
	case paint.BorderStyleOutset:
		colour = adjustBevelColor(colour, side == 1 || side == 2)
	}
	return applyOpacity(colour, opacity)
}

func splitBorderColors(spec paint.SideSpec, side int, opacity float32) (frame.Color, frame.Color) {
	darken := side == 1 || side == 2
	if spec.Style == paint.BorderStyleGroove {
		darken = !darken
	}
	return applyOpacity(adjustBevelColor(spec.Color, darken), opacity),
		applyOpacity(adjustBevelColor(spec.Color, !darken), opacity)
}

func adjustBevelColor(colour frame.Color, darken bool) frame.Color {
	alpha := colour.A()
	if alpha == 0 {
		return colour
	}
	rgb := borderStraightRGB(colour)
	luminance := borderRelativeLuminance(rgb)
	if luminance <= 0.014443844 {
		if darken {
			return borderColor(borderShadeRGB(rgb, false), alpha)
		}
		rgb = borderShadeRGB(rgb, false)
		return borderColor(borderShadeRGB(rgb, false), alpha)
	}
	if darken {
		return borderColor(borderShadeRGB(rgb, true), alpha)
	}
	if luminance > 0.83077 {
		return colour
	}
	return borderColor(borderShadeRGB(rgb, false), alpha)
}

func borderStraightRGB(colour frame.Color) [3]uint8 {
	alpha := uint32(colour.A())
	if alpha == 255 {
		return [3]uint8{colour.R(), colour.G(), colour.B()}
	}
	straight := func(channel uint8) uint8 {
		return uint8((uint32(channel)*255 + alpha/2) / alpha)
	}
	return [3]uint8{straight(colour.R()), straight(colour.G()), straight(colour.B())}
}

func borderColor(rgb [3]uint8, alpha uint8) frame.Color {
	return frame.RGBA(rgb[0], rgb[1], rgb[2], alpha)
}

func borderShadeRGB(rgb [3]uint8, darken bool) [3]uint8 {
	maxChannel := rgb[0]
	if rgb[1] > maxChannel {
		maxChannel = rgb[1]
	}
	if rgb[2] > maxChannel {
		maxChannel = rgb[2]
	}
	if maxChannel == 0 {
		if darken {
			return [3]uint8{}
		}
		return [3]uint8{84, 84, 84}
	}
	value := float32(maxChannel) / 255
	multiplier := float32(0)
	if darken {
		multiplier = max(0, (value-0.33)/value)
	} else {
		multiplier = min(1, value+0.33) / value
	}
	quantize := func(channel uint8) uint8 {
		n := int(float32(channel) * multiplier * 255.9999847 / 255)
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return uint8(n)
	}
	return [3]uint8{quantize(rgb[0]), quantize(rgb[1]), quantize(rgb[2])}
}

func borderRelativeLuminance(rgb [3]uint8) float32 {
	linear := func(channel uint8) float32 {
		value := float32(channel) / 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return float32(math.Pow(float64((value+0.055)/1.055), 2.4))
	}
	return 0.2126*linear(rgb[0]) + 0.7152*linear(rgb[1]) + 0.0722*linear(rgb[2])
}

func clampW(width, extent int32) int32 {
	if width > extent {
		return extent
	}
	return width
}

func drawText(out *frame.Bitmap, c *paint.DisplayCmd, dx, dy int32, clip frame.Rect, f *Fonts, g *GlyphAtlas, ink *frame.Rect) error {
	if g == nil && f == nil {
		return errors.New("raster: text command with neither a glyph atlas nor a font")
	}
	col := applyOpacity(c.Text.Color, c.Opacity)
	for _, gl := range c.Text.Glyphs {
		if gl.Size <= 0 {
			continue
		}
		var glyph Glyph
		if gl.GlyphID != 0 && gl.Rot == 0 && f != nil {
			glyph = f.GlyphByID(gl.Size, gl.GlyphID, gl.Slot, gl.SubX)
		} else if gl.Rot != 0 {
			if g != nil {
				glyph = g.GetRot(gl.Rune, gl.Size, gl.Slot, gl.Rot)
			} else {
				glyph = rotateGlyph(f.Glyph(gl.Size, gl.Rune, gl.Slot), gl.Rot)
			}
		} else if g != nil {
			glyph = g.GetSubpixel(gl.Rune, gl.Size, gl.Slot, gl.SubX)
		} else {
			glyph = f.GlyphSubpixel(gl.Size, gl.Rune, gl.Slot, gl.SubX)
		}
		if !glyph.Ok || (glyph.Mask == nil || glyph.Mask.Bounds().Empty()) && len(glyph.Layers) == 0 {
			continue
		}
		pen := frame.Point{X: gl.X + dx, Y: gl.Y + dy}
		if len(glyph.Layers) > 0 {
			for _, layer := range glyph.Layers {
				if layer.Mask == nil || layer.Mask.Bounds().Empty() {
					continue
				}
				layerOrigin := pen.Translate(layer.Bounds.X0, layer.Bounds.Y0)
				if ink != nil {
					mr := layer.Mask.Bounds()
					*ink = ink.Union(frame.RectAt(layerOrigin, frame.Size{W: int32(mr.Dx()), H: int32(mr.Dy())}))
				}
				layerColor := layer.Color
				if layer.Foreground {
					layerColor = col
				} else {
					layerColor = applyOpacity(layerColor, c.Opacity)
				}
				out.BlitMask(layer.Mask, layerOrigin, layerColor, clip, nil)
			}
			continue
		}
		origin := pen.Translate(glyph.Bounds.X0, glyph.Bounds.Y0)
		if ink != nil {
			mr := glyph.Mask.Bounds()
			*ink = ink.Union(frame.RectAt(origin, frame.Size{W: int32(mr.Dx()), H: int32(mr.Dy())}))
		}
		if c.Text.HasGradientRect && (!c.Text.Gradient.Empty() || !c.Text.RadialGradient.Empty()) {
			blitGradientMask(out, glyph.Mask, origin, c.Text.GradientRect.Translate(dx, dy), &c.Text.Gradient, &c.Text.RadialGradient, clip, c.Opacity)
			continue
		}
		out.BlitMask(glyph.Mask, origin, col, clip, nil)
	}
	return nil
}

func blitGradientMask(out *frame.Bitmap, mask *image.Alpha, origin frame.Point, gradRect frame.Rect, lg *frame.LinearGradient, rg *frame.RadialGradient, clip frame.Rect, opacity float32) {
	if mask == nil || mask.Bounds().Empty() || gradRect.Empty() {
		return
	}
	mr := mask.Bounds()
	dr := frame.RectAt(origin, frame.Size{W: int32(mr.Dx()), H: int32(mr.Dy())}).Intersection(clip).Intersection(out.Bounds())
	if dr.Empty() {
		return
	}
	mx0 := int(dr.X0) - int(origin.X) + mr.Min.X
	my0 := int(dr.Y0) - int(origin.Y) + mr.Min.Y
	for y, my := int(dr.Y0), my0; y < int(dr.Y1); y, my = y+1, my+1 {
		row := my*mask.Stride + mx0
		drowBase := y*out.Stride + int(dr.X0)*4
		drow := out.RGBA[drowBase : drowBase+int(dr.X1-dr.X0)*4]
		for x := int(dr.X0); x < int(dr.X1); x, row = x+1, row+1 {
			cov := mask.Pix[row]
			if cov == 0 {
				continue
			}
			var gc frame.Color
			if !rg.Empty() {
				gc = rg.ColorAt(gradRect, float64(x), float64(y))
			} else {
				gc = lg.ColorAt(gradRect, float64(x), float64(y))
			}
			if gc.A() == 0 {
				continue
			}
			covF := float32(cov) / 255
			if opacity > 0 && opacity < 1 {
				covF *= opacity
			}
			scaled := frame.ScaleAlpha(gc, uint8(covF*255+0.5))
			ox := (x - int(dr.X0)) * 4
			p := drow[ox : ox+4 : ox+4]
			dst := frame.Color(uint32(p[0])<<24 | uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3]))
			oc := frame.BlendOver(dst, scaled)
			p[0] = byte(oc >> 24)
			p[1] = byte(oc >> 16)
			p[2] = byte(oc >> 8)
			p[3] = byte(oc)
		}
	}
}

func drawImage(out *frame.Bitmap, c *paint.DisplayCmd, dx, dy int32, clip frame.Rect) {
	src := c.Image.Src
	if src == nil {
		return
	}
	box := src.Bounds()
	if !c.Image.SrcBox.Empty() {
		box = c.Image.SrcBox
	}
	if box.Empty() {
		return
	}
	dst := c.Rect.Translate(dx, dy)
	if c.Ring != nil {
		ring := c.Ring.Translate(dx, dy)
		if c.Image.Nearest {
			out.ScaleOverNearestRing(src, rectOf(box), dst, clip, opacityCoverage(c.Opacity), nil, ring)
			return
		}
		out.ScaleOverRing(src, rectOf(box), dst, clip, opacityCoverage(c.Opacity), nil, ring)
		return
	}
	if c.Image.Nearest {
		out.ScaleOverNearest(src, rectOf(box), dst, clip, opacityCoverage(c.Opacity), nil)
		return
	}
	out.ScaleOver(src, rectOf(box), dst, clip, opacityCoverage(c.Opacity), nil)
}

func rectOf(r image.Rectangle) frame.Rect {
	return frame.Rect4(int32(r.Min.X), int32(r.Min.Y), int32(r.Max.X), int32(r.Max.Y))
}

func opacityCoverage(opacity float32) uint8 {
	if opacity == 0 || opacity >= 1 {
		return 255
	}
	if opacity < 0 {
		return 0
	}
	return uint8(float32(opacity) * 255)
}

type filterSpec struct {
	name string
	arg  float64
}

func parseFilterSpecs(s string) []filterSpec {
	var out []filterSpec
	for len(s) > 0 {
		s = strings.TrimSpace(s)
		lp := strings.IndexByte(s, '(')
		if lp <= 0 {
			break
		}
		rp := strings.IndexByte(s[lp:], ')')
		if rp < 0 {
			break
		}
		name := strings.ToLower(strings.TrimSpace(s[:lp]))
		raw := strings.ToLower(strings.TrimSpace(s[lp+1 : lp+rp]))
		s = s[lp+rp+1:]
		var val float64
		var err error
		switch {
		case strings.HasSuffix(raw, "%"):
			val, err = strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64)
			val /= 100.0
		case strings.HasSuffix(raw, "deg"):
			val, err = strconv.ParseFloat(strings.TrimSuffix(raw, "deg"), 64)
		case strings.HasSuffix(raw, "rad"):
			val, err = strconv.ParseFloat(strings.TrimSuffix(raw, "rad"), 64)
			val = val * 180.0 / math.Pi
		case strings.HasSuffix(raw, "turn"):
			val, err = strconv.ParseFloat(strings.TrimSuffix(raw, "turn"), 64)
			val *= 360.0
		default:
			val, err = strconv.ParseFloat(raw, 64)
		}
		if err != nil {
			continue
		}
		out = append(out, filterSpec{name: name, arg: val})
	}
	return out
}

var scratchBitmapPool = sync.Pool{
	New: func() any {
		return &frame.Bitmap{}
	},
}

func borrowScratchBitmap(w, h int) *frame.Bitmap {
	bm := scratchBitmapPool.Get().(*frame.Bitmap)
	need := w * h * 4
	if cap(bm.RGBA) < need {
		bm.RGBA = make([]byte, need)
	} else {
		bm.RGBA = bm.RGBA[:need]
		clear(bm.RGBA)
	}
	bm.W = w
	bm.H = h
	bm.Stride = w * 4
	return bm
}

func releaseScratchBitmap(bm *frame.Bitmap) {
	if bm == nil {
		return
	}
	if cap(bm.RGBA) <= 1024*1024*4 {
		scratchBitmapPool.Put(bm)
	}
}

func drawFilteredCommand(dst *frame.Bitmap, c *paint.DisplayCmd, funcs []filterSpec, dx, dy int32, cmdClip frame.Rect, f *Fonts, g *GlyphAtlas, ink *frame.Rect) error {
	cr := c.Rect.Translate(dx, dy).Canon()
	if c.Kind == paint.CmdText {
		cr = cmdClip
	} else {
		cr = cr.Intersection(cmdClip)
	}
	cr = cr.Intersection(dst.Bounds())
	if cr.Empty() {
		return nil
	}
	tmp := borrowScratchBitmap(int(cr.W()), int(cr.H()))
	defer releaseScratchBitmap(tmp)
	ldx, ldy := dx-cr.X0, dy-cr.Y0
	localClip := cmdClip.Translate(-cr.X0, -cr.Y0).Intersection(tmp.Bounds())
	var err error
	switch c.Kind {
	case paint.CmdFill:
		if c.Ring != nil {
			tmp.FillRing(c.Ring.Translate(ldx, ldy), localClip, applyOpacity(c.Color, c.Opacity), nil)
		} else if c.Mask != nil {
			drawMaskedFill(tmp, c.Rect.Translate(ldx, ldy), applyOpacity(c.Color, c.Opacity), c.Mask, localClip)
		} else if c.Radius.Empty() {
			tmp.FillRect(c.Rect.Translate(ldx, ldy), applyOpacity(c.Color, c.Opacity), nil)
		} else {
			tmp.FillRounded(c.Rect.Translate(ldx, ldy), c.Radius, applyOpacity(c.Color, c.Opacity), nil)
		}
	case paint.CmdBorder:
		drawBorder(tmp, c, ldx, ldy, localClip)
	case paint.CmdText:
		err = drawText(tmp, c, ldx, ldy, localClip, f, g, nil)
	case paint.CmdImage:
		drawImage(tmp, c, ldx, ldy, localClip)
	case paint.CmdGradient:
		if c.Ring != nil {
			tmp.FillLinearGradientRing(c.Rect.Translate(ldx, ldy), localClip, c.Gradient, nil, c.Ring.Translate(ldx, ldy))
		} else if c.Mask != nil {
			drawMaskedGradient(tmp, c.Rect.Translate(ldx, ldy), c.Radius, &c.Gradient, nil, c.Mask, localClip)
		} else {
			tmp.FillLinearGradient(c.Rect.Translate(ldx, ldy), c.Radius, c.Gradient, nil)
		}
	case paint.CmdRadialGradient:
		if c.Ring != nil {
			tmp.FillRadialGradientRing(c.Rect.Translate(ldx, ldy), localClip, c.RadialGradient, nil, c.Ring.Translate(ldx, ldy))
		} else if c.Mask != nil {
			drawMaskedGradient(tmp, c.Rect.Translate(ldx, ldy), c.Radius, nil, &c.RadialGradient, c.Mask, localClip)
		} else {
			tmp.FillRadialGradient(c.Rect.Translate(ldx, ldy), c.Radius, c.RadialGradient, nil)
		}
	}
	if err != nil {
		return err
	}
	applyCSSFilters(tmp, funcs)
	w, h := int(cr.W()), int(cr.H())
	for y := 0; y < h; y++ {
		srcRow := tmp.RGBA[y*tmp.Stride:]
		dstRow := dst.RGBA[(int(cr.Y0)+y)*dst.Stride+int(cr.X0)*4:]
		for x := 0; x < w; x++ {
			o := x * 4
			sa := srcRow[o+3]
			if sa == 0 {
				continue
			}
			src := frame.Color(uint32(srcRow[o])<<24 | uint32(srcRow[o+1])<<16 | uint32(srcRow[o+2])<<8 | uint32(sa))
			dstc := frame.Color(uint32(dstRow[o])<<24 | uint32(dstRow[o+1])<<16 | uint32(dstRow[o+2])<<8 | uint32(dstRow[o+3]))
			outc := frame.BlendOver(dstc, src)
			dstRow[o] = byte(outc >> 24)
			dstRow[o+1] = byte(outc >> 16)
			dstRow[o+2] = byte(outc >> 8)
			dstRow[o+3] = byte(outc)
		}
	}
	return nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func applyCSSFilters(bm *frame.Bitmap, funcs []filterSpec) {
	pix := bm.RGBA
	for i := 0; i+3 < len(pix); i += 4 {
		a := float64(pix[i+3]) / 255.0
		if a == 0 {
			continue
		}
		r := float64(pix[i]) / 255.0 / a
		g := float64(pix[i+1]) / 255.0 / a
		b := float64(pix[i+2]) / 255.0 / a
		for _, fn := range funcs {
			v := fn.arg
			switch fn.name {
			case "grayscale":
				k := clamp01(v)
				lum := 0.2126*r + 0.7152*g + 0.0722*b
				r = r*(1-k) + lum*k
				g = g*(1-k) + lum*k
				b = b*(1-k) + lum*k
			case "sepia":
				k := clamp01(v)
				nr := 0.393*r + 0.769*g + 0.189*b
				ng := 0.349*r + 0.686*g + 0.168*b
				nb := 0.272*r + 0.534*g + 0.131*b
				r = clamp01(r*(1-k) + nr*k)
				g = clamp01(g*(1-k) + ng*k)
				b = clamp01(b*(1-k) + nb*k)
			case "brightness":
				if v < 0 {
					v = 0
				}
				r = clamp01(r * v)
				g = clamp01(g * v)
				b = clamp01(b * v)
			case "contrast":
				if v < 0 {
					v = 0
				}
				r = clamp01((r-0.5)*v + 0.5)
				g = clamp01((g-0.5)*v + 0.5)
				b = clamp01((b-0.5)*v + 0.5)
			case "invert":
				k := clamp01(v)
				r = r*(1-k) + (1-r)*k
				g = g*(1-k) + (1-g)*k
				b = b*(1-k) + (1-b)*k
			case "saturate":
				if v < 0 {
					v = 0
				}
				nr := (0.213+0.787*v)*r + (0.715-0.715*v)*g + (0.072-0.072*v)*b
				ng := (0.213-0.213*v)*r + (0.715+0.285*v)*g + (0.072-0.072*v)*b
				nb := (0.213-0.213*v)*r + (0.715-0.715*v)*g + (0.072+0.928*v)*b
				r, g, b = clamp01(nr), clamp01(ng), clamp01(nb)
			case "hue-rotate":
				rad := v * math.Pi / 180.0
				cosA, sinA := math.Cos(rad), math.Sin(rad)
				nr := (0.213+cosA*0.787-sinA*0.213)*r + (0.715-cosA*0.715-sinA*0.715)*g + (0.072-cosA*0.072+sinA*0.928)*b
				ng := (0.213-cosA*0.213+sinA*0.143)*r + (0.715+cosA*0.285+sinA*0.140)*g + (0.072-cosA*0.072-sinA*0.283)*b
				nb := (0.213-cosA*0.213-sinA*0.787)*r + (0.715-cosA*0.715+sinA*0.715)*g + (0.072+cosA*0.928+sinA*0.072)*b
				r, g, b = clamp01(nr), clamp01(ng), clamp01(nb)
			case "opacity":
				a *= clamp01(v)
			}
		}
		na := clamp01(a)
		pix[i] = byte(clamp01(r)*na*255.0 + 0.5)
		pix[i+1] = byte(clamp01(g)*na*255.0 + 0.5)
		pix[i+2] = byte(clamp01(b)*na*255.0 + 0.5)
		pix[i+3] = byte(na*255.0 + 0.5)
	}
}
