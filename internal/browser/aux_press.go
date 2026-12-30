package browser

type AuxPressSession interface {
	SetUserActivation(on bool)
	RightPressAt(x, y float32) bool
	RightReleaseAt(x, y float32) bool
	MiddlePressAt(x, y float32) bool
	MiddleReleaseAt(x, y float32) (auxclickPrevented, completed bool)
	SetMarked(text string) bool
	CommitText(text string) bool
}

type AuxPressDeps struct {
	DrainNavigation func()
	AfterAuxPress   func()
}

func ExecuteRightPress(session AuxPressSession, dx, dy float32, deps AuxPressDeps) bool {
	session.SetUserActivation(true)
	prevented := session.RightPressAt(dx, dy)
	session.SetUserActivation(false)
	deps.DrainNavigation()
	deps.AfterAuxPress()
	return prevented
}

func ExecuteRightRelease(session AuxPressSession, dx, dy float32, deps AuxPressDeps) bool {
	session.SetUserActivation(true)
	session.RightReleaseAt(dx, dy)
	session.SetUserActivation(false)
	deps.DrainNavigation()
	return true
}

func ExecuteMiddlePress(session AuxPressSession, dx, dy float32, deps AuxPressDeps) bool {
	session.SetUserActivation(true)
	session.MiddlePressAt(dx, dy)
	session.SetUserActivation(false)
	deps.DrainNavigation()
	deps.AfterAuxPress()
	return true
}

type MiddleReleaseDeps struct {
	ResolveLink     func(href string) string
	OpenBackground  func(targetURL string)
	DrainNavigation func()
}

func ExecuteMiddleRelease(session AuxPressSession, dx, dy float32, linkHref string, deps MiddleReleaseDeps) bool {
	session.SetUserActivation(true)
	prevented, completed := session.MiddleReleaseAt(dx, dy)
	session.SetUserActivation(false)
	if completed && !prevented && linkHref != "" {
		if targetURL := deps.ResolveLink(linkHref); targetURL != "" {
			deps.OpenBackground(targetURL)
		}
	}
	deps.DrainNavigation()
	return true
}

type IMEEventDeps struct {
	Reflow  func()
	Repaint func()
}

func ExecuteIMEEvent(session AuxPressSession, action IMEAction, text string, deps IMEEventDeps) bool {
	var changed bool
	switch action {
	case IMEActionMarked:
		changed = session.SetMarked(text)
	case IMEActionCommit:
		changed = session.CommitText(text)
	default:
		return false
	}
	plan := PlanIMEAction(action, changed)
	if plan.Reflow {
		deps.Reflow()
	}
	if plan.Repaint {
		deps.Repaint()
	}
	return plan.Handled
}
