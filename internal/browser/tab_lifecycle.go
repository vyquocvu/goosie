package browser

type TabSwitchDeps struct {
	CloseFind       func()
	SetIMEOff       func()
	LockScroll      func() func()
	ActiveTab       func() any
	SaveScroll      func(tab any)
	SwitchTo        func(id uint64)
	RestoreViewport func(newTab any)
	PauseMedia      func(tab any)
	EnsureVisible   func()
	SyncToolbar     func()
	Publish         func()
}

func ExecuteSwitchTab(id uint64, deps TabSwitchDeps) {
	deps.CloseFind()
	deps.SetIMEOff()
	unlock := deps.LockScroll()
	cur := deps.ActiveTab()
	if cur != nil {
		deps.SaveScroll(cur)
	}
	deps.SwitchTo(id)
	newTab := deps.ActiveTab()
	if newTab != nil {
		deps.RestoreViewport(newTab)
	}
	unlock()
	if cur != nil {
		deps.PauseMedia(cur)
	}
	if newTab == nil {
		return
	}
	deps.EnsureVisible()
	deps.SyncToolbar()
	deps.Publish()
}

type NewTabDeps struct {
	CloseFind     func()
	ActiveTab     func() any
	SaveScroll    func(tab any)
	CreateTab     func() (tab any, id uint64)
	SwitchTo      func(id uint64)
	EnsureVisible func()
	SyncToolbar   func()
	BlankLayer    func() any
	SetLayer      func(tab any, layer any)
	SetBGColor    func(tab any)
	PublishPlan   func(tab any, layer any)
	Publish       func()
}

func ExecuteNewTab(deps NewTabDeps) {
	deps.CloseFind()
	if cur := deps.ActiveTab(); cur != nil {
		deps.SaveScroll(cur)
	}
	tab, id := deps.CreateTab()
	deps.SwitchTo(id)
	deps.EnsureVisible()
	deps.SyncToolbar()
	layer := deps.BlankLayer()
	deps.SetLayer(tab, layer)
	deps.SetBGColor(tab)
	deps.PublishPlan(tab, layer)
	deps.Publish()
}

type CloseTabDeps struct {
	CloseFind           func()
	ReleaseTab          func()
	CloseTabMgr         func()
	HasWindowContexts   bool
	RemoveWindowContext func()
	ShowActive          func()
}

func ExecuteCloseTab(tabFound bool, deps CloseTabDeps) {
	deps.CloseFind()
	if tabFound {
		deps.ReleaseTab()
	}
	deps.CloseTabMgr()
	if deps.HasWindowContexts {
		deps.RemoveWindowContext()
	}
	deps.ShowActive()
}

func FindTabIndex(ids []uint64, target uint64) int {
	for i, id := range ids {
		if id == target {
			return i
		}
	}
	return -1
}

func CloseOtherTabIDs(ids []uint64, pinned []bool, keepID uint64) (releaseIdx []int, removed []uint64) {
	for i, id := range ids {
		if id == keepID {
			continue
		}
		removed = append(removed, id)
		if i < len(pinned) && pinned[i] {
			continue
		}
		releaseIdx = append(releaseIdx, i)
	}
	return releaseIdx, removed
}

type CloseTabsDeps struct {
	CloseFind           func()
	ReleaseTab          func(idx int)
	CloseTabsMgr        func()
	HasWindowContexts   bool
	RemoveWindowContext func(id uint64)
	ShowActive          func()
}

func ExecuteCloseOtherTabs(ids []uint64, pinned []bool, keepID uint64, deps CloseTabsDeps) {
	deps.CloseFind()
	releaseIdx, removed := CloseOtherTabIDs(ids, pinned, keepID)
	for _, idx := range releaseIdx {
		deps.ReleaseTab(idx)
	}
	deps.CloseTabsMgr()
	if deps.HasWindowContexts {
		for _, id := range removed {
			deps.RemoveWindowContext(id)
		}
	}
	deps.ShowActive()
}

func CloseTabsToRightIDs(ids []uint64, pinned []bool, fromIdx int) (releaseIdx []int, removed []uint64) {
	if fromIdx < 0 || fromIdx+1 >= len(ids) {
		return nil, nil
	}
	for i := fromIdx + 1; i < len(ids); i++ {
		if i < len(pinned) && pinned[i] {
			continue
		}
		releaseIdx = append(releaseIdx, i)
		removed = append(removed, ids[i])
	}
	return releaseIdx, removed
}

func ExecuteCloseTabsToRight(ids []uint64, pinned []bool, fromIdx int, deps CloseTabsDeps) {
	deps.CloseFind()
	if fromIdx < 0 {
		return
	}
	releaseIdx, removed := CloseTabsToRightIDs(ids, pinned, fromIdx)
	for _, idx := range releaseIdx {
		deps.ReleaseTab(idx)
	}
	deps.CloseTabsMgr()
	if deps.HasWindowContexts {
		for _, id := range removed {
			deps.RemoveWindowContext(id)
		}
	}
	deps.ShowActive()
}
