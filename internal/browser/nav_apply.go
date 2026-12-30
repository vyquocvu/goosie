package browser

import "strings"

type NavDownloadOutcome uint8

const (
	NavDownloadNone NavDownloadOutcome = iota
	NavDownloadSaved
	NavDownloadPaused
)

type NavDownloadDeps struct {
	ClearTabLoading     func()
	ClearToolbarLoading func()
	PrintSaved          func()
	UpdateDownloadStats func()
}

func ExecuteNavDownloadOutcome(outcome NavDownloadOutcome, deps NavDownloadDeps) bool {
	switch outcome {
	case NavDownloadSaved:
		deps.ClearTabLoading()
		deps.ClearToolbarLoading()
		deps.PrintSaved()
		deps.UpdateDownloadStats()
		return true
	case NavDownloadPaused:
		deps.ClearTabLoading()
		deps.ClearToolbarLoading()
		deps.UpdateDownloadStats()
		return true
	}
	return false
}

type NavErrorDeps struct {
	ClearTabLoading func()
	ClearTabError   func()
	SetTabError     func(msg string)
	ClearToolbar    func()
	SetToolbarError func(msg string)
	PrintError      func()
	BuildErrorPage  func(suppressURLUpdate bool)
}

func ExecuteNavError(err error, deps NavErrorDeps) {
	deps.ClearTabLoading()
	kind := ClassifyNavError(err)
	if kind == NavErrorDownloadCanceled {
		deps.ClearTabError()
		deps.ClearToolbar()
		return
	}
	deps.SetTabError(err.Error())
	deps.SetToolbarError(err.Error())
	deps.PrintError()
	if kind != NavErrorCanceled {
		deps.BuildErrorPage(NavErrorSuppressesURLUpdate(kind))
	}
}

type NavHistoryDeps struct {
	ReplaceState   func()
	PushState      func()
	StepTraverse   func() bool
	ReplaceCurrent func()
	ClearRequest   func()
}

func ExecuteNavHistory(action NavHistoryAction, traversedDelta int, isPost bool, finalURL, requestedURL string, deps NavHistoryDeps) bool {
	switch action {
	case NavHistoryReplace:
		deps.ReplaceState()
	case NavHistoryPush:
		deps.PushState()
	}
	traversed := false
	if traversedDelta != 0 {
		if deps.StepTraverse() {
			traversed = true
			deps.ReplaceCurrent()
			if ShouldClearTraverseRequest(isPost, finalURL, requestedURL) {
				deps.ClearRequest()
			}
		}
	}
	return traversed
}

type NavPlacementDeps struct {
	SyncFocusAndPlan func()
	ResetScroll      func()
	ScrollToAnchor   func()
	RestoreTraversal func()
	ClearLoading     func()
	SyncToolbar      func()
	Publish          func()
}

func ExecuteNavPlacement(isActive, noHistory, traversed bool, finalURL string, deps NavPlacementDeps) {
	if isActive {
		deps.SyncFocusAndPlan()
		if !noHistory {
			deps.ResetScroll()
			if strings.Contains(finalURL, "#") {
				deps.ScrollToAnchor()
			}
		} else if traversed {
			deps.RestoreTraversal()
		}
		deps.ClearLoading()
		deps.SyncToolbar()
		deps.Publish()
	} else if traversed {
		deps.RestoreTraversal()
	}
}

func ExecuteNavStaleGate(tabFound, serialMismatch bool, closeStale func()) bool {
	if !tabFound || serialMismatch {
		closeStale()
		return true
	}
	return false
}

func NavDocumentLinks(hasDoc, hasClient bool, favicon func() string, manifest func() string) (faviconURL, manifestURL string) {
	if !hasDoc {
		return "", ""
	}
	faviconURL = favicon()
	if hasClient {
		manifestURL = manifest()
	}
	return faviconURL, manifestURL
}

func NavDownloadOutcomeFor(downloadPath string, paused bool) NavDownloadOutcome {
	if downloadPath != "" {
		return NavDownloadSaved
	}
	if paused {
		return NavDownloadPaused
	}
	return NavDownloadNone
}

func ShouldCarryNavRequest(isPost, urlMatches bool) bool {
	return isPost && urlMatches
}

type ErrorPageInstallDeps struct {
	HasLayer          bool
	SuppressURLUpdate bool
	SetLayer          func()
	SetSession        func()
	SetBGColor        func()
	SetURL            func()
	SetTitle          func()
	CloseOldSession   func()
	IsActive          func() bool
	SyncAndPublish    func()
}

func ExecuteErrorPageInstall(deps ErrorPageInstallDeps) {
	if !deps.HasLayer {
		return
	}
	deps.SetLayer()
	deps.SetSession()
	deps.SetBGColor()
	if !deps.SuppressURLUpdate {
		deps.SetURL()
	}
	deps.SetTitle()
	deps.CloseOldSession()
	if deps.IsActive != nil && deps.IsActive() {
		deps.SyncAndPublish()
	}
}

func ExecuteNavPostApply(hasSession bool, registerCallbacks, launchDeferred, launchNav func()) {
	if !hasSession {
		return
	}
	registerCallbacks()
	launchDeferred()
	launchNav()
}

type NavSerialGateDeps struct {
	Lock         func()
	Unlock       func()
	Serial       func() uint64
	ClearLoading func()
}

func ExecuteNavSerialGate(resultSerial uint64, deps NavSerialGateDeps) bool {
	deps.Lock()
	defer deps.Unlock()
	if deps.Serial() != resultSerial {
		return true
	}
	deps.ClearLoading()
	return false
}

func ExecuteNavHistoryApply(traversed, hasSession, incognito, hasHistory bool, url string, applyEntry, recordVisit func()) {
	if traversed && hasSession {
		applyEntry()
	}
	if ShouldRecordVisit(incognito, hasHistory, url) {
		recordVisit()
	}
}
