package browser

import "github.com/vyquocvu/goosie/internal/frame"

type PresentTailDeps struct {
	DrawSuggestions func() frame.Rect
	DrawContextMenu func() frame.Rect
	DrawMainMenu    func() frame.Rect
	SetLastChromeH  func()
	Present         func(merged []frame.Rect) error
}

func ExecutePresentTail(merged []frame.Rect, deps PresentTailDeps) error {
	merged = AppendNonEmptyRect(merged, deps.DrawSuggestions())
	merged = AppendNonEmptyRect(merged, deps.DrawContextMenu())
	merged = AppendNonEmptyRect(merged, deps.DrawMainMenu())
	deps.SetLastChromeH()
	return deps.Present(merged)
}

type PresentMainPathDeps struct {
	OutResized          bool
	ContentFull         bool
	SetupChrome         func()
	ChromeHeightChanged func() bool
	ChromeEqual         func() bool
	CopyChromeRows      func()
	CopyFullContent     func()
	CopyDamage          func()
	MergeAndPresent     func(chromeChanged, fullCopy bool) error
}

func ExecutePresentMainPath(deps PresentMainPathDeps) error {
	deps.SetupChrome()
	chromeChanged, fullCopy := PresentCopyPlan(deps.OutResized, deps.ChromeHeightChanged(), deps.ContentFull, deps.ChromeEqual())
	if fullCopy || chromeChanged {
		deps.CopyChromeRows()
	}
	if fullCopy {
		deps.CopyFullContent()
	} else {
		deps.CopyDamage()
	}
	return deps.MergeAndPresent(chromeChanged, fullCopy)
}
