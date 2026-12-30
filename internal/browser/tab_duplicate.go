package browser

type DuplicateTabDeps struct {
	CloseFind           func()
	ActiveTab           func() any
	SaveScroll          func(tab any)
	Duplicate           func(active any) (any, bool)
	EnsureVisible       func()
	SyncToolbar         func()
	SetupBlank          func(tab any)
	PublishPlanViewport func(tab any)
	Publish             func()
	TabURL              func(tab any) string
	NavigateNoHistory   func(url string)
}

func finishRestoredTab(tab any, deps DuplicateTabDeps) {
	deps.EnsureVisible()
	deps.SyncToolbar()
	deps.SetupBlank(tab)
	deps.PublishPlanViewport(tab)
	deps.Publish()
	if u := deps.TabURL(tab); u != "" {
		deps.NavigateNoHistory(u)
	}
}

func ExecuteDuplicateTab(deps DuplicateTabDeps) {
	deps.CloseFind()
	active := deps.ActiveTab()
	if active == nil {
		return
	}
	deps.SaveScroll(active)
	tab, ok := deps.Duplicate(active)
	if !ok || tab == nil {
		return
	}
	finishRestoredTab(tab, deps)
}

type ReopenTabDeps struct {
	CloseFind           func()
	ActiveTab           func() any
	SaveScroll          func(tab any)
	Reopen              func() (any, bool)
	EnsureVisible       func()
	SyncToolbar         func()
	SetupBlank          func(tab any)
	PublishPlanViewport func(tab any)
	Publish             func()
	TabURL              func(tab any) string
	NavigateNoHistory   func(url string)
}

func ExecuteReopenTab(deps ReopenTabDeps) {
	deps.CloseFind()
	if cur := deps.ActiveTab(); cur != nil {
		deps.SaveScroll(cur)
	}
	tab, ok := deps.Reopen()
	if !ok || tab == nil {
		return
	}
	finishRestoredTab(tab, DuplicateTabDeps{
		EnsureVisible:       deps.EnsureVisible,
		SyncToolbar:         deps.SyncToolbar,
		SetupBlank:          deps.SetupBlank,
		PublishPlanViewport: deps.PublishPlanViewport,
		Publish:             deps.Publish,
		TabURL:              deps.TabURL,
		NavigateNoHistory:   deps.NavigateNoHistory,
	})
}
