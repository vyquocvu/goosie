package browser

import "github.com/vyquocvu/goosie/internal/frame"

type FullscreenPresentDeps struct {
	EnsureSize       func()
	SetPresentedSize func()
	CopyPixels       func()
	DrawContextMenu  func() frame.Rect
	DrawMainMenu     func() frame.Rect
	Bounds           func() frame.Rect
	Damage           []frame.Rect
	ContentFull      bool
	Present          func(merged []frame.Rect) error
}

func ExecuteFullscreenPresent(deps FullscreenPresentDeps) error {
	deps.EnsureSize()
	deps.SetPresentedSize()
	deps.CopyPixels()
	var extra []frame.Rect
	extra = AppendNonEmptyRect(extra, deps.DrawContextMenu())
	extra = AppendNonEmptyRect(extra, deps.DrawMainMenu())
	merged := MergeFullscreenDamage(deps.Bounds(), deps.Damage, extra, deps.ContentFull)
	return deps.Present(merged)
}

func ExecuteOpenLinkInBackground(isIncognito bool, createTab func(incognito bool) any, setupBlank func(tab any), navigate func(tab any)) {
	tab := createTab(isIncognito)
	setupBlank(tab)
	navigate(tab)
}
