package browser

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/js"
)

type ScriptNavigationAction uint8

const (
	ScriptNavigationNone ScriptNavigationAction = iota
	ScriptNavigationSameDocument
	ScriptNavigationAssign
	ScriptNavigationReplace
	ScriptNavigationHistoryPush
	ScriptNavigationHistoryReplace
	ScriptNavigationHistoryTraverse
	ScriptNavigationReload
	ScriptNavigationOpenWindow
	ScriptNavigationCloseWindow
	ScriptNavigationFocusWindow
)

func ClassifyScriptNavigation(request js.NavigationRequest, tabURL string) ScriptNavigationAction {
	switch request.Kind {
	case js.NavigationAssign, js.NavigationReplace:
		if request.URL == "" {
			return ScriptNavigationNone
		}
		if SameDocumentURL(tabURL, request.URL) {
			return ScriptNavigationSameDocument
		}
		if request.Kind == js.NavigationReplace {
			return ScriptNavigationReplace
		}
		return ScriptNavigationAssign
	case js.NavigationHistoryPush:
		return ScriptNavigationHistoryPush
	case js.NavigationHistoryReplace:
		return ScriptNavigationHistoryReplace
	case js.NavigationHistoryTraverse:
		return ScriptNavigationHistoryTraverse
	case js.NavigationReload:
		return ScriptNavigationReload
	case js.NavigationOpenWindow:
		return ScriptNavigationOpenWindow
	case js.NavigationCloseWindow:
		return ScriptNavigationCloseWindow
	case js.NavigationFocusWindow:
		return ScriptNavigationFocusWindow
	}
	return ScriptNavigationNone
}

func ScriptPopupName(target string) string {
	if strings.EqualFold(target, "_blank") {
		return ""
	}
	return target
}

func PopupSeedOrigin(requestURL string, noOpener bool, sessionOrigin, sourceURL string) string {
	origin := ""
	if !noOpener {
		origin = sessionOrigin
	}
	if IsAboutBlankURL(requestURL) && !noOpener && origin == "" {
		origin = BrowsingContextOrigin(sourceURL)
	}
	return origin
}

type ScriptNavigationExecDeps struct {
	SameDocument   func()
	Assign         func()
	Replace        func()
	HistoryPush    func()
	HistoryReplace func()
	Traverse       func()
	Reload         func()
	OpenWindow     func()
	CloseWindow    func()
	FocusWindow    func()
}

func ExecuteScriptNavigation(action ScriptNavigationAction, deps ScriptNavigationExecDeps) {
	switch action {
	case ScriptNavigationSameDocument:
		deps.SameDocument()
	case ScriptNavigationAssign:
		deps.Assign()
	case ScriptNavigationReplace:
		deps.Replace()
	case ScriptNavigationHistoryPush:
		deps.HistoryPush()
	case ScriptNavigationHistoryReplace:
		deps.HistoryReplace()
	case ScriptNavigationHistoryTraverse:
		deps.Traverse()
	case ScriptNavigationReload:
		deps.Reload()
	case ScriptNavigationOpenWindow:
		deps.OpenWindow()
	case ScriptNavigationCloseWindow:
		deps.CloseWindow()
	case ScriptNavigationFocusWindow:
		deps.FocusWindow()
	}
}
