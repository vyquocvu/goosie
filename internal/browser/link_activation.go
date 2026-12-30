package browser

type LinkActivationDeps struct {
	OpenNewTab      func()
	NavigateSameTab func()
}

func ExecuteLinkActivation(hrefEmpty, hasTab bool, targetURL string, disposition LinkDisposition, deps LinkActivationDeps) {
	if hrefEmpty || !hasTab || targetURL == "" {
		return
	}
	switch disposition {
	case LinkDispositionNewTab:
		deps.OpenNewTab()
	case LinkDispositionSameTab:
		deps.NavigateSameTab()
	}
}

type OpenNewTabDeps struct {
	SwitchExisting    func()
	CreateAndNavigate func()
}

func ExecuteOpenLinkInNewTab(hasExisting bool, deps OpenNewTabDeps) {
	if hasExisting {
		deps.SwitchExisting()
		return
	}
	deps.CreateAndNavigate()
}

type HoverCursorDeps struct {
	DefaultCursor    uint8
	PointerCursor    uint8
	ContentCursor    func() uint8
	BookmarkHoverSet bool
	TabBarCursor     func() uint8
	CurrentHover     uint8
	SetHover         func(uint8)
	ApplyCursor      func(uint8)
}

func ExecuteHoverCursor(zone HoverZone, deps HoverCursorDeps) {
	cursor := deps.DefaultCursor
	switch zone {
	case HoverZoneContent:
		cursor = deps.ContentCursor()
	case HoverZoneBookmarksBar:
		if deps.BookmarkHoverSet {
			cursor = deps.PointerCursor
		}
	case HoverZoneTabBar:
		cursor = deps.TabBarCursor()
	}
	if cursor == deps.CurrentHover {
		return
	}
	deps.SetHover(cursor)
	deps.ApplyCursor(cursor)
}
