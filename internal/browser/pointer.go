package browser

import "math"

const (
	MinZoom  = 0.25
	MaxZoom  = 5.0
	ZoomStep = 0.1
)

func ClampZoom(z float64) float64 {
	if z < MinZoom {
		return MinZoom
	}
	if z > MaxZoom {
		return MaxZoom
	}
	return z
}

func NextZoom(current float64, delta float64) float64 {
	if current <= 0 || math.IsNaN(current) || math.IsInf(current, 0) {
		current = 1.0
	}
	switch {
	case delta == 0:
		current = 1.0
	case math.IsNaN(delta):
	default:
		current = ClampZoom(current + delta)
	}
	return current
}

func ScrollScreenHeight(h int32) int32 {
	page := h * 9 / 10
	if page < 1 {
		page = 1
	}
	return page
}

func ScrollKeyTargetY(key rune, shift bool, offsetY int32, viewportH int32, layerBottomY int32) (int32, bool) {
	page := ScrollScreenHeight(viewportH)
	switch key {
	case ' ':
		if shift {
			return offsetY - page, true
		}
		return offsetY + page, true
	case KeyPageUp:
		return offsetY - page, true
	case KeyPageDown:
		return offsetY + page, true
	case 0xF704:
		return 0, true
	case 0xF705:
		return layerBottomY - viewportH, true
	default:
		return 0, false
	}
}

func ArrowScrollDelta(key rune, step int32) (int32, int32, bool) {
	switch key {
	case 0xF700:
		return 0, -step, true
	case 0xF701:
		return 0, step, true
	case 0xF702:
		return -step, 0, true
	case 0xF703:
		return step, 0, true
	default:
		return 0, 0, false
	}
}

func ClampScrollXY(x int32, y int32, layerMaxX int32, layerMaxY int32, viewportW int32, viewportH int32) (int32, int32) {
	maxX := layerMaxX - viewportW
	if maxX < 0 {
		maxX = 0
	}
	if x < 0 {
		x = 0
	} else if x > maxX {
		x = maxX
	}
	maxY := layerMaxY - viewportH
	if maxY < 0 {
		maxY = 0
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	return x, y
}

func DragThresholdExceeded(startX int32, startY int32, currentX int32, currentY int32) bool {
	dx := float64(currentX - startX)
	dy := float64(currentY - startY)
	return dx*dx+dy*dy >= 25
}
