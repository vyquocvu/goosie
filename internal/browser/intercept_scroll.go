package browser

type InterceptScrollDeps struct {
	PosY             int32
	TabH             int32
	ChromeH          int32
	ChromeHidden     bool
	HasToolbar       bool
	HasContentScroll bool
	CurrentTabScroll int32
	DeltaX           int32
	DeltaY           int32
	Scale            int32
	StripMetrics     func() (stripW, n int32, overflow bool)
	SetTabScroll     func(target, n, stripW int32)
	NotifyChanged    func()
	ContentScroll    func(adjustedY int32) bool
}

func ExecuteInterceptScroll(deps InterceptScrollDeps) bool {
	stripOverflow := false
	var stripW, n int32
	if !deps.ChromeHidden && deps.PosY < deps.TabH && deps.HasToolbar {
		stripW, n, stripOverflow = deps.StripMetrics()
	}
	switch ClassifyScrollRoute(deps.PosY, deps.TabH, deps.ChromeH, deps.ChromeHidden, deps.HasToolbar, stripOverflow, deps.HasContentScroll) {
	case ScrollRouteTabStrip:
		deps.SetTabScroll(TabStripScrollTarget(deps.CurrentTabScroll, deps.DeltaX, deps.DeltaY, deps.Scale), n, stripW)
		deps.NotifyChanged()
		return true
	case ScrollRouteContent:
		return deps.ContentScroll(deps.PosY - deps.ChromeH)
	}
	return false
}
