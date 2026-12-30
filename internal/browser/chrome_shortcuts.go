package browser

type TabShortcut int

const (
	TabShortcutNone TabShortcut = iota
	TabShortcutFocusAddress
	TabShortcutNewTab
	TabShortcutReopenTab
	TabShortcutNewWindow
	TabShortcutNewIncognitoTab
	TabShortcutPrintPDF
	TabShortcutToggleBookmarksBar
	TabShortcutToggleFullscreen
	TabShortcutOpenFind
	TabShortcutFindStep
	TabShortcutFindOpen
	TabShortcutDeviceEmulation
	TabShortcutDuplicateTab
	TabShortcutBookmarkPage
	TabShortcutReaderMode
	TabShortcutReload
	TabShortcutInspect
	TabShortcutViewSource
	TabShortcutOpenBookmarks
	TabShortcutHistory
	TabShortcutDownloads
	TabShortcutSettings
	TabShortcutCopy
	TabShortcutCloseActiveTab
	TabShortcutSwitchTabCycle
	TabShortcutSwitchTabNumber
	TabShortcutConsumeNoop
	TabShortcutZoomIn
	TabShortcutZoomOut
	TabShortcutZoomReset
)

func TabShortcutAction(key rune, command, shift, option, hasToolbar, findActive bool, tabCount, activeIndex int) (TabShortcut, int) {
	if !command {
		return TabShortcutNone, 0
	}
	shiftArg := 0
	if shift {
		shiftArg = 1
	}
	switch {
	case key == 'l' || key == 'L':
		if hasToolbar {
			return TabShortcutFocusAddress, 0
		}
		return TabShortcutNone, 0
	case key == 't' || key == 'T':
		if shift {
			return TabShortcutReopenTab, 0
		}
		return TabShortcutNewTab, 0
	case (key == 'n' || key == 'N') && shift:
		return TabShortcutNewIncognitoTab, 0
	case (key == 'n' || key == 'N') && !shift:
		return TabShortcutNewWindow, 0
	case key == 'p' || key == 'P':
		if shift {
			return TabShortcutNewIncognitoTab, 0
		}
		return TabShortcutPrintPDF, 0
	case (key == 'b' || key == 'B') && shift:
		return TabShortcutToggleBookmarksBar, 0
	case key == 'f' || key == 'F':
		if shift {
			return TabShortcutToggleFullscreen, 0
		}
		if hasToolbar {
			return TabShortcutOpenFind, 0
		}
		return TabShortcutNone, 0
	case key == 'g' || key == 'G':
		if !hasToolbar {
			return TabShortcutNone, 0
		}
		if findActive {
			return TabShortcutFindStep, shiftArg
		}
		return TabShortcutFindOpen, shiftArg
	case (key == 'm' || key == 'M') && shift:
		return TabShortcutDeviceEmulation, 0
	case key == 'd' || key == 'D':
		if shift {
			return TabShortcutDuplicateTab, 0
		}
		return TabShortcutBookmarkPage, 0
	case key == 'r' || key == 'R':
		if shift {
			return TabShortcutReaderMode, 0
		}
		return TabShortcutReload, 0
	case (key == 'i' || key == 'I') && option:
		return TabShortcutInspect, 0
	case (key == 'u' || key == 'U') && option:
		return TabShortcutViewSource, 0
	case (key == 'b' || key == 'B') && option:
		return TabShortcutOpenBookmarks, 0
	case key == 'y' || key == 'Y':
		return TabShortcutHistory, 0
	case key == 'j' || key == 'J':
		return TabShortcutDownloads, 0
	case key == ',':
		return TabShortcutSettings, 0
	case key == 'c' || key == 'C':
		return TabShortcutCopy, 0
	case key == 'w' || key == 'W':
		return TabShortcutCloseActiveTab, 0
	case key == '\t':
		if tabCount <= 1 {
			return TabShortcutConsumeNoop, 0
		}
		index := activeIndex
		if shift {
			index = (index - 1 + tabCount) % tabCount
		} else {
			index = (index + 1) % tabCount
		}
		return TabShortcutSwitchTabCycle, index
	case key >= '1' && key <= '9':
		n := int(key - '1')
		if n < tabCount {
			return TabShortcutSwitchTabNumber, n
		}
		return TabShortcutNone, 0
	case key == '=' || key == '+':
		return TabShortcutZoomIn, 0
	case key == '-':
		return TabShortcutZoomOut, 0
	case key == '0':
		return TabShortcutZoomReset, 0
	}
	return TabShortcutNone, 0
}

func TabShortcutSnapshot(hasToolbar bool, readFindActive func() bool, hasTabMgr bool, readTabCounts func() (int, int)) (bool, int, int) {
	findActive := false
	if hasToolbar {
		findActive = readFindActive()
	}
	tabCount, activeIndex := 0, 0
	if hasTabMgr {
		tabCount, activeIndex = readTabCounts()
	}
	return findActive, tabCount, activeIndex
}

func AddressEditKey(key rune, command, control bool) bool {
	if !command && !control {
		return false
	}
	switch key {
	case 'a', 'A', 'c', 'C', 'v', 'V', 'x', 'X', 'z', 'Z', 'y', 'Y':
		return true
	}
	return false
}
