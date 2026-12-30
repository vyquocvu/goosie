package browser

type ScrollXYDeps struct {
	HasTab       bool
	HasLayer     bool
	HasScheduler bool
	BoundsMaxX   int32
	BoundsMaxY   int32
	ViewportW    int32
	ViewportH    int32
	OffsetX      int32
	OffsetY      int32
	Apply        func(x, y int32)
}

func ExecuteScrollContentToXY(x, y int32, deps ScrollXYDeps) bool {
	if !deps.HasTab || !deps.HasLayer || !deps.HasScheduler {
		return false
	}
	x, y = ClampScrollXY(x, y, deps.BoundsMaxX, deps.BoundsMaxY, deps.ViewportW, deps.ViewportH)
	if deps.OffsetX != x || deps.OffsetY != y {
		deps.Apply(x, y)
	}
	return true
}
