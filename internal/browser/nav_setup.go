package browser

import "context"

type NavSetupDeps struct {
	CancelExisting       func()
	NewContext           func() (context.Context, context.CancelFunc)
	WithTrust            func(ctx context.Context) context.Context
	WithSource           func(ctx context.Context) context.Context
	WithTarget           func(ctx context.Context) context.Context
	ScriptNavigation     bool
	WithScriptNavigation func(ctx context.Context) context.Context
	ShieldsDisabled      bool
	WithShieldsDisabled  func(ctx context.Context) context.Context
	Finish               func(cancel context.CancelFunc) uint64
}

func ExecuteNavSetup(deps NavSetupDeps) (context.Context, uint64) {
	deps.CancelExisting()
	ctx, cancel := deps.NewContext()
	ctx = deps.WithTrust(ctx)
	ctx = deps.WithSource(ctx)
	ctx = deps.WithTarget(ctx)
	if deps.ScriptNavigation {
		ctx = deps.WithScriptNavigation(ctx)
	}
	if deps.ShieldsDisabled {
		ctx = deps.WithShieldsDisabled(ctx)
	}
	serial := deps.Finish(cancel)
	return ctx, serial
}

func ExecuteCloseFindIfActive(isActive bool, closeFind func()) {
	if isActive {
		closeFind()
	}
}

func ExecuteCloseSuggestions(hasToolbar, isActive bool, closeSuggestions func()) {
	if hasToolbar && isActive {
		closeSuggestions()
	}
}

func ExecuteTraverseCloseSuggestions(hasToolbar bool, closeSuggestions func()) {
	if hasToolbar {
		closeSuggestions()
	}
}

type NavMarkLoadingDeps struct {
	HasToolbar        bool
	IsActive          bool
	SetTabLoading     func()
	ClearTabError     func()
	SetToolbarLoading func()
	ClearToolbarError func()
	Publish           func()
}

func ExecuteNavMarkLoading(deps NavMarkLoadingDeps) {
	deps.SetTabLoading()
	deps.ClearTabError()
	if deps.HasToolbar && deps.IsActive {
		deps.SetToolbarLoading()
		deps.ClearToolbarError()
	}
	deps.Publish()
}

type TraverseNavMarkLoadingDeps struct {
	HasToolbar        bool
	SetTabLoading     func()
	ClearTabError     func()
	SetToolbarLoading func()
	Publish           func()
}

func ExecuteTraverseNavMarkLoading(deps TraverseNavMarkLoadingDeps) {
	deps.SetTabLoading()
	deps.ClearTabError()
	if deps.HasToolbar {
		deps.SetToolbarLoading()
	}
	deps.Publish()
}
