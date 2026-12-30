package browser

import "github.com/vyquocvu/goosie/internal/frame"

func EffectiveDPR(configDPR, zoom float32, preset *DevicePreset) float32 {
	if preset != nil {
		return preset.DPR * zoom
	}
	return configDPR * zoom
}

type PaintBoundsDeps struct {
	Paint        func() (any, error)
	BuildLayer   func(list any) any
	ExtentOf     func(dl any) frame.Rect
	Bounds       func(painted frame.Rect) (frame.Rect, error)
	Budget       func(extent frame.Rect) (int, int64, error)
	ReportPaint  func(error)
	ReportBounds func(error)
	ReportBudget func(error)
}

type PaintBoundsResult struct {
	LayerDL     any
	Extent      frame.Rect
	BudgetTiles int
	BudgetBytes int64
}

func PaintBoundBudget(deps PaintBoundsDeps) (PaintBoundsResult, bool) {
	list, err := deps.Paint()
	if err != nil {
		deps.ReportPaint(err)
		return PaintBoundsResult{}, false
	}
	dl := deps.BuildLayer(list)
	extent, err := deps.Bounds(deps.ExtentOf(dl))
	if err != nil {
		deps.ReportBounds(err)
		return PaintBoundsResult{}, false
	}
	tiles, bytes, err := deps.Budget(extent)
	if err != nil {
		deps.ReportBudget(err)
		return PaintBoundsResult{}, false
	}
	return PaintBoundsResult{LayerDL: dl, Extent: extent, BudgetTiles: tiles, BudgetBytes: bytes}, true
}

func ExecutePumpPaced(hasSession bool, pump func() bool, repaint func() bool) bool {
	if !hasSession {
		return false
	}
	if !pump() {
		return false
	}
	return repaint()
}
