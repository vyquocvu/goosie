package browser

type TabContextMenuExecDeps struct {
	NewTab             func()
	ReopenTab          func()
	SwitchAndReload    func()
	SwitchAndDuplicate func()
	TogglePin          func()
	Close              func()
	CloseOthers        func()
	CloseRight         func()
}

func ExecuteTabContextMenuAction(action TabContextMenuAction, parseOK bool, deps TabContextMenuExecDeps) {
	switch action {
	case TabContextMenuNew:
		deps.NewTab()
		return
	case TabContextMenuReopen:
		deps.ReopenTab()
		return
	}
	if !parseOK {
		return
	}
	switch action {
	case TabContextMenuReload:
		deps.SwitchAndReload()
	case TabContextMenuDuplicate:
		deps.SwitchAndDuplicate()
	case TabContextMenuTogglePin:
		deps.TogglePin()
	case TabContextMenuClose:
		deps.Close()
	case TabContextMenuCloseOthers:
		deps.CloseOthers()
	case TabContextMenuCloseRight:
		deps.CloseRight()
	}
}

type ToggleTabPinDeps struct {
	TogglePin     func()
	EnsureVisible func()
	SyncToolbar   func()
}

func ExecuteToggleTabPin(hasTabMgr bool, deps ToggleTabPinDeps) {
	if !hasTabMgr {
		return
	}
	deps.TogglePin()
	deps.EnsureVisible()
	deps.SyncToolbar()
}

type ShowActiveTabDeps struct {
	EnsureVisible func()
	SyncToolbar   func()
	PublishPlan   func()
	SetViewport   func()
	Publish       func()
}

func ExecuteShowActiveTabAfterBatch(hasTabMgr bool, tabCount int, hasActiveTab, hasLayer bool, deps ShowActiveTabDeps) {
	if !hasTabMgr || tabCount == 0 {
		return
	}
	if !hasActiveTab {
		return
	}
	deps.EnsureVisible()
	deps.SyncToolbar()
	if hasLayer {
		deps.PublishPlan()
	}
	deps.SetViewport()
	deps.Publish()
}
