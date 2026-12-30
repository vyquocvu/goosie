package browser

type WindowKeyInterceptDeps struct {
	IMEHandledNonRelease bool
	IsRelease            bool
	Key                  rune
	CmdMod               bool
	CtrlMod              bool
	CancelDrag           func() bool
	ContextMenuVisible   func() bool
	MainMenuVisible      func() bool
	Fullscreen           bool
	FocusAddress         func() bool
	ContentDirect        func() bool
	HideContextMenu      func()
	HideMainMenu         func()
	ToggleFullscreen     func()
	AddressEdit          func()
}

func ExecuteWindowKeyIntercept(deps WindowKeyInterceptDeps) (classified bool, result bool) {
	cancelHandled := false
	if !deps.IMEHandledNonRelease && !deps.IsRelease && deps.Key == 0x1B {
		cancelHandled = deps.CancelDrag != nil && deps.CancelDrag()
	}
	switch ClassifyWindowKey(WindowKeySnapshot{
		IMEHandledNonRelease: deps.IMEHandledNonRelease,
		IsRelease:            deps.IsRelease,
		Key:                  deps.Key,
		CancelDragHandled:    cancelHandled,
		ContextMenuVisible:   deps.ContextMenuVisible != nil && deps.ContextMenuVisible(),
		MainMenuVisible:      deps.MainMenuVisible != nil && deps.MainMenuVisible(),
		Fullscreen:           deps.Fullscreen,
		FocusAddress:         deps.FocusAddress != nil && deps.FocusAddress(),
		AddressEditKey:       AddressEditKey(deps.Key, deps.CmdMod, deps.CtrlMod),
	}) {
	case WindowKeyContentDirect:
		return true, deps.ContentDirect != nil && deps.ContentDirect()
	case WindowKeyCancelHandled:
		return true, true
	case WindowKeyHideContextMenu:
		deps.HideContextMenu()
		return true, true
	case WindowKeyHideMainMenu:
		deps.HideMainMenu()
		return true, true
	case WindowKeyToggleFullscreen:
		deps.ToggleFullscreen()
		return true, true
	case WindowKeyAddressEdit:
		deps.AddressEdit()
		return true, true
	}
	return false, false
}
