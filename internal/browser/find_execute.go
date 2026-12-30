package browser

import "github.com/vyquocvu/goosie/internal/frame"

type RunFindDeps struct {
	HasToolbar     bool
	ResetState     func(query string)
	HasSession     func() bool
	StoreSignature func()
	IsBlankQuery   func() bool
	ClearFind      func()
	Find           func() int
	SetFindResult  func(count, idx int)
	SetFindActive  func(idx int)
	ScrollToMatch  func(idx int)
	Repaint        func()
}

func ExecuteRunFind(query string, deps RunFindDeps) {
	if !deps.HasToolbar {
		return
	}
	deps.ResetState(query)
	if !deps.HasSession() {
		return
	}
	deps.StoreSignature()
	if deps.IsBlankQuery() {
		deps.ClearFind()
		deps.Repaint()
		return
	}
	count := deps.Find()
	deps.SetFindResult(count, 0)
	if count == 0 {
		deps.SetFindActive(-1)
	} else {
		deps.SetFindActive(0)
		deps.ScrollToMatch(0)
	}
	deps.Repaint()
}

type RefreshFindDeps struct {
	HasToolbar        bool
	QueryBlank        func() bool
	ToolbarFindCounts func() (bool, int)
	HasSession        func() bool
	SignatureChanged  func() bool
	FindMatches       func() int
	ZeroIdx           func()
	SetIdx            func(idx int)
	SetFindResult     func(count, idx int)
	SetFindActive     func(idx int)
	Repaint           func()
}

func ExecuteRefreshFind(deps RefreshFindDeps) {
	if !deps.HasToolbar || deps.QueryBlank() {
		return
	}
	active, idx := deps.ToolbarFindCounts()
	if !active {
		return
	}
	if !deps.HasSession() {
		return
	}
	if !deps.SignatureChanged() {
		return
	}
	count := deps.FindMatches()
	if count == 0 {
		deps.ZeroIdx()
		deps.SetFindResult(0, 0)
		deps.SetFindActive(-1)
		deps.Repaint()
		return
	}
	idx = ClampFindIndex(idx, count)
	deps.SetIdx(idx)
	deps.SetFindResult(count, idx)
	deps.SetFindActive(idx)
	deps.Repaint()
}

type FindStepDeps struct {
	MatchCount              func() int
	StepIdx                 func() int
	SetFindResult           func(count, idx int)
	ScrollToMatch           func(idx int)
	SetFindActiveAndRepaint func()
}

func ExecuteFindStep(backward bool, deps FindStepDeps) {
	count := deps.MatchCount()
	if count == 0 {
		return
	}
	idx := deps.StepIdx()
	deps.SetFindResult(count, idx)
	deps.ScrollToMatch(idx)
	deps.SetFindActiveAndRepaint()
}

func ExecuteScrollToMatch(valid, hasTab, hasScheduler bool, y int32, viewportY int32, viewportSize, targetSize frame.Size, apply func()) {
	if !valid || !hasTab || !hasScheduler {
		return
	}
	if viewportY == y && viewportSize == targetSize {
		return
	}
	apply()
}

type CloseFindDeps struct {
	ResetState         func()
	ClearFindIfSession func()
	HasToolbar         bool
	ResetFindCounts    func()
	FindActive         func() bool
	CloseFindBar       func()
}

func ExecuteCloseFind(deps CloseFindDeps) {
	deps.ResetState()
	deps.ClearFindIfSession()
	if !deps.HasToolbar {
		return
	}
	deps.ResetFindCounts()
	if deps.FindActive() {
		deps.CloseFindBar()
	}
}
