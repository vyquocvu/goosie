package browser

import (
	"math"

	"github.com/vyquocvu/goosie/internal/frame"
)

func PointInRect(r frame.Rect, x, y int32) bool {
	return x >= r.X0 && x < r.X1 && y >= r.Y0 && y < r.Y1
}

func ContentDeviceHeight(winH, chromeH int32) int32 {
	h := winH - chromeH
	if h < 0 {
		return 0
	}
	return h
}

func TabStripScrollTarget(current, deltaX, deltaY, scale int32) int32 {
	if scale == 0 {
		return current
	}
	return current + (deltaX+deltaY)/scale
}

func AppendNonEmptyRect(rects []frame.Rect, r frame.Rect) []frame.Rect {
	if !r.Empty() {
		rects = append(rects, r)
	}
	return rects
}

func MergePresentDamage(outBounds frame.Rect, damage []frame.Rect, chromeH int32, outResized, chromeHeightChanged, contentFull, chromeChanged, fullCopy bool) []frame.Rect {
	merged := make([]frame.Rect, 0, len(damage)+3)
	if outResized || chromeHeightChanged || contentFull {
		merged = append(merged, outBounds)
	} else if chromeChanged {
		if chromeH > 0 {
			merged = append(merged, frame.Rect4(0, 0, outBounds.X1, chromeH))
		}
	}
	if !fullCopy {
		for _, r := range damage {
			if r.Empty() {
				continue
			}
			merged = append(merged, frame.Rect4(r.X0, r.Y0+chromeH, r.X1, r.Y1+chromeH))
		}
	}
	return merged
}

func BitmapSizeIs(cur *frame.Bitmap, w, h int) bool {
	return cur != nil && cur.W == w && cur.H == h
}

func CopyChromeRows(dst, src *frame.Bitmap, chromeH int32) {
	for y := int32(0); y < chromeH; y++ {
		copy(dst.RGBA[int(y)*dst.Stride:int(y)*dst.Stride+dst.Stride], src.RGBA[int(y)*src.Stride:int(y)*src.Stride+src.Stride])
	}
}

func MergeFullscreenDamage(bounds frame.Rect, damage, extra []frame.Rect, contentFull bool) []frame.Rect {
	merged := append(make([]frame.Rect, 0, len(damage)+2), damage...)
	merged = append(merged, extra...)
	if contentFull {
		merged = []frame.Rect{bounds}
	}
	return merged
}

func CopyDamageRegions(dst, src *frame.Bitmap, damage []frame.Rect, chromeH int32) {
	for _, r := range damage {
		CopyBitmapRegion(dst, src, r, chromeH)
	}
}

func PresentCopyPlan(outResized, chromeHeightChanged, contentFull, chromeEqual bool) (chromeChanged, fullCopy bool) {
	resizedOrHeightChanged := outResized || chromeHeightChanged
	chromeChanged = resizedOrHeightChanged || !chromeEqual
	fullCopy = resizedOrHeightChanged || contentFull
	return chromeChanged, fullCopy
}

func EnsureBitmapSize(cur *frame.Bitmap, w, h int) *frame.Bitmap {
	if BitmapSizeIs(cur, w, h) {
		return cur
	}
	return frame.NewBitmap(w, h)
}

func CopyBitmapPixels(dst, src *frame.Bitmap) {
	copy(dst.RGBA, src.RGBA)
}

func SelectionDamageRect(oldR frame.Rect, oldOK bool, newR frame.Rect, newOK bool, scale float32) frame.Rect {
	var x0, y0, x1, y1 int32
	first := true
	add := func(r frame.Rect) {
		dx0 := int32(math.Floor(float64(r.X0) * float64(scale)))
		dy0 := int32(math.Floor(float64(r.Y0) * float64(scale)))
		dx1 := int32(math.Ceil(float64(r.X1) * float64(scale)))
		dy1 := int32(math.Ceil(float64(r.Y1) * float64(scale)))
		if first || dx0 < x0 {
			x0 = dx0
		}
		if first || dy0 < y0 {
			y0 = dy0
		}
		if first || dx1 > x1 {
			x1 = dx1
		}
		if first || dy1 > y1 {
			y1 = dy1
		}
		first = false
	}
	if oldOK {
		add(oldR)
	}
	if newOK {
		add(newR)
	}
	if first {
		return frame.Rect{}
	}
	return frame.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
}
