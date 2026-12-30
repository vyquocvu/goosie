package browser

type TabShortcutExecDeps struct {
	FocusURL            func()
	SetIMEOff           func()
	NotifyAccessibility func()
	OnNewTab            func()
	OnReopenTab         func()
	OnNewWindow         func()
	OnNewIncognitoTab   func()
	OnPrintPDF          func()
	ToggleBookmarksBar  func()
	ToggleFullscreen    func()
	OpenFind            func()
	StepFind            func(forward bool)
	OnDeviceEmulation   func()
	OnDuplicateTab      func()
	OnBookmark          func()
	OnReaderMode        func()
	OnReload            func()
	OnInspect           func()
	OnViewSource        func()
	OnBookmarks         func()
	OnHistory           func()
	OnDownloads         func()
	OnSettings          func()
	OnCopy              func() bool
	CloseActiveTab      func() bool
	SwitchTab           func() bool
	OnZoom              func(delta float64)
}

func ExecuteCloseActiveTab(hasTabMgr bool, activeTabID func() (uint64, bool), hasHandler bool, closeTab func(uint64)) bool {
	if !hasTabMgr {
		return false
	}
	id, ok := activeTabID()
	if ok && hasHandler {
		closeTab(id)
		return true
	}
	return false
}

func ExecuteShortcutSwitchTab(hasHandler bool, tabID func() uint64, switchTab func(uint64)) bool {
	if hasHandler {
		switchTab(tabID())
		return true
	}
	return false
}

func invokeOptional(fn func()) bool {
	if fn == nil {
		return false
	}
	fn()
	return true
}

func ExecuteTabShortcut(action TabShortcut, arg int, deps TabShortcutExecDeps) bool {
	switch action {
	case TabShortcutFocusAddress:
		deps.FocusURL()
		deps.SetIMEOff()
		deps.NotifyAccessibility()
		return true
	case TabShortcutNewTab:
		return invokeOptional(deps.OnNewTab)
	case TabShortcutReopenTab:
		return invokeOptional(deps.OnReopenTab)
	case TabShortcutNewWindow:
		return invokeOptional(deps.OnNewWindow)
	case TabShortcutNewIncognitoTab:
		return invokeOptional(deps.OnNewIncognitoTab)
	case TabShortcutPrintPDF:
		return invokeOptional(deps.OnPrintPDF)
	case TabShortcutToggleBookmarksBar:
		deps.ToggleBookmarksBar()
		return true
	case TabShortcutToggleFullscreen:
		deps.ToggleFullscreen()
		return true
	case TabShortcutOpenFind:
		deps.OpenFind()
		deps.SetIMEOff()
		deps.NotifyAccessibility()
		return true
	case TabShortcutFindStep:
		deps.StepFind(arg != 0)
		return true
	case TabShortcutFindOpen:
		deps.OpenFind()
		deps.SetIMEOff()
		deps.NotifyAccessibility()
		if arg != 0 {
			deps.StepFind(true)
		}
		return true
	case TabShortcutDeviceEmulation:
		return invokeOptional(deps.OnDeviceEmulation)
	case TabShortcutDuplicateTab:
		return invokeOptional(deps.OnDuplicateTab)
	case TabShortcutBookmarkPage:
		return invokeOptional(deps.OnBookmark)
	case TabShortcutReaderMode:
		return invokeOptional(deps.OnReaderMode)
	case TabShortcutReload:
		return invokeOptional(deps.OnReload)
	case TabShortcutInspect:
		return invokeOptional(deps.OnInspect)
	case TabShortcutViewSource:
		return invokeOptional(deps.OnViewSource)
	case TabShortcutOpenBookmarks:
		return invokeOptional(deps.OnBookmarks)
	case TabShortcutHistory:
		return invokeOptional(deps.OnHistory)
	case TabShortcutDownloads:
		return invokeOptional(deps.OnDownloads)
	case TabShortcutSettings:
		return invokeOptional(deps.OnSettings)
	case TabShortcutCopy:
		if deps.OnCopy != nil && deps.OnCopy() {
			return true
		}
	case TabShortcutCloseActiveTab:
		if deps.CloseActiveTab != nil && deps.CloseActiveTab() {
			return true
		}
	case TabShortcutSwitchTabCycle:
		deps.SwitchTab()
		return true
	case TabShortcutSwitchTabNumber:
		if deps.SwitchTab != nil && deps.SwitchTab() {
			return true
		}
	case TabShortcutConsumeNoop:
		return true
	case TabShortcutZoomIn:
		if deps.OnZoom != nil {
			deps.OnZoom(ZoomStep)
			return true
		}
	case TabShortcutZoomOut:
		if deps.OnZoom != nil {
			deps.OnZoom(-ZoomStep)
			return true
		}
	case TabShortcutZoomReset:
		if deps.OnZoom != nil {
			deps.OnZoom(0)
			return true
		}
	}
	return false
}
