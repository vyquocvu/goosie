package browser

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/viewsource"
)

func ExecuteCopySelection(hasTabSession bool, hasSelection func() bool, writeClipboard func(text string), selectionText func() string) bool {
	if !hasTabSession || !hasSelection() {
		return false
	}
	writeClipboard(selectionText())
	return true
}

func ViewSourceTargetURL(currentURL string) (string, bool) {
	if currentURL == "" {
		return "", false
	}
	return viewsource.WrapViewSourceURL(currentURL), true
}

func ExecuteViewSourceTab(hasTabMgr bool, activeURL func() string, newTab func(), navigate func(url string)) {
	if !hasTabMgr {
		return
	}
	target, ok := ViewSourceTargetURL(activeURL())
	if !ok {
		return
	}
	newTab()
	navigate(target)
}

func ExecutePrintToPDF(hasTabSession bool, outPath string, export func() error, reportError func(error), reportSuccess func(path string)) {
	if !hasTabSession {
		return
	}
	if err := export(); err != nil {
		reportError(err)
		return
	}
	reportSuccess(outPath)
}

func ShouldSaveActiveSession(privateMode, paced, hasActiveFile, disabled bool) bool {
	return !privateMode && !paced && hasActiveFile && !disabled
}

func ShouldSkipSessionSave(hasCrashed bool, tabCount int, firstURL string) bool {
	if hasCrashed || tabCount == 0 {
		return true
	}
	return tabCount == 1 && strings.HasPrefix(strings.ToLower(firstURL), "goosie://restore")
}
