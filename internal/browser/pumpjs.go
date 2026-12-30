package browser

type PumpJSDeps struct {
	HasTabMgr                       bool
	PumpPaced                       func() bool
	LockScrollSync                  func() bool
	HasTabSession                   func() bool
	HasViewportDependentPositioning func() bool
	FocusedBefore                   func() any
	FlushWindowContexts             func() bool
	PumpJS                          func() bool
	KickDeferredImages              func()
	FocusChanged                    func(before any) bool
	SyncContentFocus                func()
	ServiceFilePicker               func() bool
	DrainNavigation                 func() bool
	HasScriptTimeout                func() bool
	InstallUnresponsivePrompt       func() bool
	Repaint                         func()
	RepaintScroll                   func() bool
}

func ExecutePumpJS(deps PumpJSDeps) bool {
	if !deps.HasTabMgr {
		return deps.PumpPaced()
	}
	scrollSynced := deps.LockScrollSync()
	changed := false
	if scrollSynced && deps.HasTabSession() && deps.HasViewportDependentPositioning() {
		if deps.RepaintScroll == nil || !deps.RepaintScroll() {
			changed = true
		}
	}
	if !deps.HasTabSession() {
		return false
	}
	before := deps.FocusedBefore()
	if deps.FlushWindowContexts() {
		changed = true
	}
	if deps.PumpJS() {
		changed = true
	}
	deps.KickDeferredImages()
	if deps.FocusChanged(before) {
		deps.SyncContentFocus()
		changed = true
	}
	if deps.ServiceFilePicker() {
		changed = true
	}
	if deps.DrainNavigation() {
		changed = true
	}
	if !changed {
		return false
	}
	if deps.HasScriptTimeout() {
		if deps.InstallUnresponsivePrompt() {
			return true
		}
	}
	deps.Repaint()
	return true
}
