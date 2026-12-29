package frame

import "math"

func BlendDot(buf *Bitmap, x, y int, c Color, cov float64) {
	if cov <= 0 {
		return
	}
	if cov > 1 {
		cov = 1
	}
	buf.Set(x, y, BlendOver(buf.At(x, y), ScaleColor(c, float32(cov))))
}

func DrawLineAA(buf *Bitmap, x0, y0, x1, y1, thick float64, c Color) {
	minX := int(math.Floor(math.Min(x0, x1) - thick/2 - 1))
	maxX := int(math.Ceil(math.Max(x0, x1) + thick/2 + 1))
	minY := int(math.Floor(math.Min(y0, y1) - thick/2 - 1))
	maxY := int(math.Ceil(math.Max(y0, y1) + thick/2 + 1))
	dx := x1 - x0
	dy := y1 - y0
	len2 := dx*dx + dy*dy
	for py := minY; py <= maxY; py++ {
		for px := minX; px <= maxX; px++ {
			fx := float64(px) + 0.5
			fy := float64(py) + 0.5
			t := 0.0
			if len2 > 0 {
				t = ((fx-x0)*dx + (fy-y0)*dy) / len2
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
			}
			ddx := fx - (x0 + t*dx)
			ddy := fy - (y0 + t*dy)
			dist := math.Sqrt(ddx*ddx + ddy*ddy)
			BlendDot(buf, px, py, c, thick/2+0.5-dist)
		}
	}
}
