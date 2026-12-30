package browser

type OpenWindowDeps struct {
	NoTabMgr          bool
	EmptyURL          bool
	ValidPopupURL     bool
	RequestURL        string
	Target            string
	SeedHandle        string
	HasWindowContexts bool
	AllocateRoot      func() string
	SetSeedHandle     func(handle string)
	OpenerOrigin      func() string
	SourceURL         func() string
	ApplyOrigin       func(origin string)
	FindNamed         func(name string) any
	SwitchTo          func(tab any)
	RegisterAlias     func(existing any)
	Navigate          func()
	NewTab            func()
	ActiveTab         func() any
	CurrentSource     func() any
	SameTab           func(a, b any) bool
	SetName           func(tab any, name string)
	RegisterNew       func(tab any)
	NoOpener          bool
}

func ExecuteOpenWindowForScript(deps OpenWindowDeps) {
	if deps.NoTabMgr || deps.EmptyURL || !deps.ValidPopupURL {
		return
	}
	name := ScriptPopupName(deps.Target)
	handle := deps.SeedHandle
	if deps.HasWindowContexts {
		if handle == "" {
			handle = deps.AllocateRoot()
		}
	} else if handle == "" {
		return
	}
	deps.SetSeedHandle(handle)
	deps.ApplyOrigin(PopupSeedOrigin(deps.RequestURL, deps.NoOpener, deps.OpenerOrigin(), deps.SourceURL()))
	if name != "" && !deps.NoOpener {
		if existing := deps.FindNamed(name); existing != nil {
			deps.SwitchTo(existing)
			if deps.HasWindowContexts {
				deps.RegisterAlias(existing)
			}
			deps.Navigate()
			return
		}
	}
	deps.NewTab()
	active := deps.ActiveTab()
	if active == nil || deps.SameTab(active, deps.CurrentSource()) {
		return
	}
	deps.SetName(active, name)
	if deps.HasWindowContexts {
		deps.RegisterNew(active)
	}
	deps.Navigate()
}
