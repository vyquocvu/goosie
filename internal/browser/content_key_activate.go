package browser

import "github.com/vyquocvu/goosie/internal/dom"

type ContentKeyActivateSession interface {
	Focused() *dom.Node
	SetUserActivation(on bool)
	KeyDown(key string, shift, ctrl, alt, meta bool) bool
	HasHeldKey(key string) bool
	HeldKeyPrevented(key string) bool
	PressKey(key string, shift, ctrl, alt, meta bool) bool
	HasPseudoClassRule(pseudo string) bool
	CanDeferControlEditReflow() bool
	RestyleAndReflow(viewportW float32) error
}

type ContentKeyActivateDeps struct {
	IsActivatable          func(*dom.Node) bool
	IsSpaceActivatable     func(*dom.Node) bool
	RefreshActiveContent   func()
	ReflowAfterControlEdit func()
	Repaint                func()
	ReportReflowError      func(error)
	ContentWidth           func() float32
}

func DispatchContentKeyActivation(session ContentKeyActivateSession, key rune, keyName string, shift, ctrl, alt, meta bool, deps ContentKeyActivateDeps) bool {
	isCmd := ctrl || meta
	if !isCmd {
		focused := session.Focused()
		if focused != nil && ShouldActivateFocused(key, deps.IsActivatable(focused), deps.IsSpaceActivatable(focused)) {
			session.SetUserActivation(true)
			session.KeyDown(keyName, shift, ctrl, alt, meta)
			session.SetUserActivation(false)
			if session.HasHeldKey(keyName) && !session.HeldKeyPrevented(keyName) {
				deps.RefreshActiveContent()
			}
			return true
		}
	}
	if key == '\t' && !isCmd {
		oldFocus := session.Focused()
		session.PressKey("Tab", shift, ctrl, alt, meta)
		focusChanged := session.Focused() != oldFocus
		observesFocus := HasFocusObservingRule(session.HasPseudoClassRule, false)
		if focusChanged && observesFocus && !session.CanDeferControlEditReflow() {
			if err := session.RestyleAndReflow(deps.ContentWidth()); err != nil {
				deps.ReportReflowError(err)
			}
		} else {
			deps.ReflowAfterControlEdit()
		}
		deps.Repaint()
		return true
	}
	return false
}
