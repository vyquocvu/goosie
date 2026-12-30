package browser

type SyncViewportDecision uint8

const (
	SyncViewportMatch SyncViewportDecision = iota
	SyncViewportRawEqualsTab
	SyncViewportPushTab
	SyncViewportPullViewport
)

func DecideSyncViewport(tabX, tabY, vpX, vpY, rawX, rawY, lastX, lastY int32) SyncViewportDecision {
	if tabX == vpX && tabY == vpY {
		return SyncViewportMatch
	}
	if rawX == tabX && rawY == tabY {
		return SyncViewportRawEqualsTab
	}
	if vpX == lastX && vpY == lastY {
		return SyncViewportPushTab
	}
	return SyncViewportPullViewport
}

type SyncViewportDeps struct {
	SetLastSynced     func(x, y int32)
	PushTabToViewport func()
	PullViewportToTab func()
}

func ExecuteSyncViewportScroll(decision SyncViewportDecision, vpX, vpY int32, deps SyncViewportDeps) bool {
	switch decision {
	case SyncViewportMatch:
		deps.SetLastSynced(vpX, vpY)
		return false
	case SyncViewportRawEqualsTab:
		return false
	case SyncViewportPushTab:
		deps.PushTabToViewport()
		return true
	case SyncViewportPullViewport:
		deps.PullViewportToTab()
		return true
	}
	return false
}
