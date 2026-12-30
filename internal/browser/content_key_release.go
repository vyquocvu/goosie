package browser

import "github.com/vyquocvu/goosie/internal/dom"

type ContentKeyReleaseSession interface {
	HasKeyDown(key string) bool
	HeldKeyPrevented(key string) bool
	HasHeldKey(key string) bool
	SetUserActivation(on bool)
	KeyUp(key string, shift, ctrl, alt, meta bool) bool
	Focused() *dom.Node
}

type ContentKeyReleaseDeps struct {
	RefreshActiveContent func()
	FinishActivation     func(focused *dom.Node, enter bool) bool
}

func ExecuteContentKeyRelease(session ContentKeyReleaseSession, keyName string, key rune, shift, ctrl, alt, meta bool, deps ContentKeyReleaseDeps) bool {
	if !session.HasKeyDown(keyName) {
		return false
	}
	prevented := session.HeldKeyPrevented(keyName)
	held := session.HasHeldKey(keyName)
	focused := session.Focused()
	enter := key == '\r' || key == '\n'
	activated := false
	if held {
		session.SetUserActivation(true)
		activated = session.KeyUp(keyName, shift, ctrl, alt, meta)
		session.SetUserActivation(false)
	} else {
		activated = session.KeyUp(keyName, shift, ctrl, alt, meta)
	}
	if !activated {
		if held && !prevented {
			deps.RefreshActiveContent()
		}
		return true
	}
	return deps.FinishActivation(focused, enter)
}

type FinishKeyActivationDeps struct {
	HandleLinkClick          func(href string)
	ServiceFilePicker        func() bool
	DrainNavigation          func() bool
	ReflowAfterControlChange func()
}

func ExecuteFinishKeyActivation(focusedTag, href string, enter bool, deps FinishKeyActivationDeps) bool {
	if enter && focusedTag == "a" && href != "" {
		deps.HandleLinkClick(href)
		return true
	}
	if deps.ServiceFilePicker() {
		return true
	}
	if deps.DrainNavigation() {
		return true
	}
	deps.ReflowAfterControlChange()
	return true
}

type NavCallbackSession interface {
	SetViewportScrollCallback(func(x, y float64))
	SetPrintCallback(func())
}

func RegisterNavSessionCallbacks(sess NavCallbackSession, isCurrent func() bool, applyScroll func(x, y float64), print func()) {
	sess.SetViewportScrollCallback(func(x, y float64) {
		if !isCurrent() {
			return
		}
		applyScroll(x, y)
	})
	sess.SetPrintCallback(func() {
		if isCurrent() {
			print()
		}
	})
}
