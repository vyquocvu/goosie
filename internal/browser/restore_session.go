package browser

import "strings"

func IsRestoreURL(url string) bool {
	return strings.HasPrefix(strings.ToLower(url), "goosie://restore")
}

func ShouldNavigateRestoredActive(url string) bool {
	return url != "" && !IsRestoreURL(url)
}

func RestoredActiveIndex(totalCurrent, savedCount, active int) (int, bool) {
	if active < 0 {
		return 0, false
	}
	idx := totalCurrent - savedCount + active
	if idx < 0 || idx >= totalCurrent {
		return 0, false
	}
	return idx, true
}

type RestoreCrashedSessionDeps struct {
	HasSavedTabs       bool
	HasTabMgr          bool
	SingleRestoreTab   func() bool
	ApplySessionState  func()
	RestoreTabs        func()
	ActiveURL          func() string
	MarkRestoredScroll func()
	NavigateActive     func()
	Save               func()
}

func ExecuteRestoreCrashedSession(deps RestoreCrashedSessionDeps) {
	if !deps.HasSavedTabs || !deps.HasTabMgr {
		return
	}
	if deps.SingleRestoreTab != nil && deps.SingleRestoreTab() {
		deps.ApplySessionState()
	} else {
		deps.RestoreTabs()
	}
	if deps.ActiveURL != nil && deps.MarkRestoredScroll != nil && deps.NavigateActive != nil && ShouldNavigateRestoredActive(deps.ActiveURL()) {
		deps.MarkRestoredScroll()
		deps.NavigateActive()
	}
	if deps.Save != nil {
		deps.Save()
	}
}
