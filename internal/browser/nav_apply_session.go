package browser

func WindowBindOrigin(sessionOrigin, url string) string {
	if sessionOrigin != "" {
		return sessionOrigin
	}
	return BrowsingContextOrigin(url)
}

type NavSessionApplyDeps struct {
	SetLayer          func()
	BindWindowContext func()
	SetSession        func()
	SetBGColor        func()
	ClearFavicon      func()
	SetURL            func()
	SetTitle          func()
	CloseOldSession   func()
}

func ExecuteNavSessionApply(deps NavSessionApplyDeps) {
	deps.SetLayer()
	deps.BindWindowContext()
	deps.SetSession()
	deps.SetBGColor()
	deps.ClearFavicon()
	deps.SetURL()
	deps.SetTitle()
	deps.CloseOldSession()
}

func ExecuteReleaseActivation(isReleaseWithButton bool, activate func() bool, style func()) {
	if isReleaseWithButton && activate() {
		style()
	}
}

func ExecuteHoverMotion(isMotionNoButton bool, updateHover func(), contentHover func()) {
	if !isMotionNoButton {
		return
	}
	updateHover()
	contentHover()
}
