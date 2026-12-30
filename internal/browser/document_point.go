package browser

import "github.com/vyquocvu/goosie/internal/frame"

func DocumentPoint(contentX, contentY int32, configDPR, zoom float32, offset frame.Point) (float32, float32) {
	dpr := configDPR
	if dpr <= 0 {
		dpr = 1
	}
	if zoom <= 0 {
		zoom = 1
	}
	effectiveDPR := dpr * zoom
	return float32(contentX+offset.X) / effectiveDPR,
		float32(contentY+offset.Y) / effectiveDPR
}
