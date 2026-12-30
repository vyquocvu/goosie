package browser

import (
	"bytes"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/frame"
)

func ShiftAccessibilityY(nodes []ax.Node, dy float32) []ax.Node {
	out := make([]ax.Node, len(nodes))
	for i, node := range nodes {
		node.Y0 += dy
		node.Y1 += dy
		node.Children = ShiftAccessibilityY(node.Children, dy)
		out[i] = node
	}
	return out
}

func TranslateAxRect(r frame.Rect, dy int32) frame.Rect {
	r.Y0 += dy
	r.Y1 += dy
	return r
}

func DamageCovers(bounds frame.Rect, damage []frame.Rect) bool {
	for _, r := range damage {
		if r.X0 <= bounds.X0 && r.Y0 <= bounds.Y0 && r.X1 >= bounds.X1 && r.Y1 >= bounds.Y1 {
			return true
		}
	}
	return false
}

func BitmapRegionEqual(a, b *frame.Bitmap, rows int32) bool {
	if a == nil || b == nil || a.W != b.W || rows < 0 || rows > int32(a.H) || rows > int32(b.H) {
		return false
	}
	rowBytes := int(a.W) * 4
	for y := 0; y < int(rows); y++ {
		aStart := y * a.Stride
		bStart := y * b.Stride
		if !bytes.Equal(a.RGBA[aStart:aStart+rowBytes], b.RGBA[bStart:bStart+rowBytes]) {
			return false
		}
	}
	return true
}

func CopyBitmapRegion(dst, src *frame.Bitmap, r frame.Rect, dy int32) {
	if dst == nil || src == nil || r.Empty() {
		return
	}
	x0, y0 := r.X0, r.Y0
	x1, y1 := r.X1, r.Y1
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > int32(src.W) {
		x1 = int32(src.W)
	}
	if x1 > int32(dst.W) {
		x1 = int32(dst.W)
	}
	if y1 > int32(src.H) {
		y1 = int32(src.H)
	}
	if y0+dy < 0 {
		y0 = -dy
	}
	if y1+dy > int32(dst.H) {
		y1 = int32(dst.H) - dy
	}
	if x1 <= x0 || y1 <= y0 {
		return
	}
	rowBytes := int(x1-x0) * 4
	for y := y0; y < y1; y++ {
		srcStart := int(y)*src.Stride + int(x0)*4
		dstStart := int(y+dy)*dst.Stride + int(x0)*4
		copy(dst.RGBA[dstStart:dstStart+rowBytes], src.RGBA[srcStart:srcStart+rowBytes])
	}
}

func PillCorners(r float32) frame.Corners {
	rad := frame.Radius{X: r, Y: r}
	return frame.Corners{TL: rad, TR: rad, BR: rad, BL: rad}
}
