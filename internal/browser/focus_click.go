package browser

import "github.com/vyquocvu/goosie/internal/frame"

type FocusClickSession interface {
	BeginRangePointerDragAt(x, y float32) bool
	FocusDamageRect() frame.Rect
	SetUserActivation(on bool)
	ClickAt(x, y float32) bool
	PressFocusChanged() bool
	FocusedEditable() bool
	CanDeferControlEditReflow() bool
	HasPseudoClassRule(pseudo string) bool
	RestyleAndReflow(viewportW float32) error
}

type SelectDirection uint8

const (
	SelectLeft SelectDirection = iota
	SelectRight
	SelectUp
	SelectDown
)

func SelectDirectionForKey(key rune) (SelectDirection, bool) {
	switch key {
	case 0xF702:
		return SelectLeft, true
	case 0xF703:
		return SelectRight, true
	case 0xF700:
		return SelectUp, true
	case 0xF701:
		return SelectDown, true
	}
	return 0, false
}

type FocusClickDeps struct {
	DocPoint                 func(contentX, contentY int32) (float32, float32)
	SetIME                   func(on bool)
	SetIMEFromFocused        func()
	ReflowAfterControlEdit   func()
	RepaintEmpty             func()
	ServiceFilePicker        func() bool
	DrainNavigation          func() bool
	ReflowAfterControlChange func()
	FocusDamage              func(prev frame.Rect) frame.Rect
	RepaintDamage            func(frame.Rect)
	ReportReflowError        func(error)
	ContentWidth             func() float32
}

func ExecuteFocusClick(session FocusClickSession, contentX, contentY int32, deps FocusClickDeps) bool {
	dx, dy := deps.DocPoint(contentX, contentY)
	if session.BeginRangePointerDragAt(dx, dy) {
		deps.SetIME(false)
		deps.ReflowAfterControlEdit()
		deps.RepaintEmpty()
		return true
	}
	prevFocusRect := session.FocusDamageRect()
	session.SetUserActivation(true)
	activated := session.ClickAt(dx, dy)
	session.SetUserActivation(false)
	if activated {
		if session.PressFocusChanged() {
			deps.SetIMEFromFocused()
			if !session.CanDeferControlEditReflow() && HasFocusObservingRule(session.HasPseudoClassRule, false) {
				if err := session.RestyleAndReflow(deps.ContentWidth()); err != nil {
					deps.ReportReflowError(err)
				}
			}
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
	if !session.PressFocusChanged() {
		return false
	}
	deps.SetIMEFromFocused()
	didReflow := false
	if !session.CanDeferControlEditReflow() && HasFocusObservingRule(session.HasPseudoClassRule, true) {
		didReflow = true
		if err := session.RestyleAndReflow(deps.ContentWidth()); err != nil {
			deps.ReportReflowError(err)
		}
	}
	if didReflow {
		deps.RepaintEmpty()
	} else {
		deps.RepaintDamage(deps.FocusDamage(prevFocusRect))
	}
	return true
}

func ExecuteAfterAuxPress(session FocusClickSession, deps FocusClickDeps) {
	if session == nil || !session.PressFocusChanged() {
		return
	}
	deps.SetIMEFromFocused()
	if !session.CanDeferControlEditReflow() && HasFocusObservingRule(session.HasPseudoClassRule, false) {
		if err := session.RestyleAndReflow(deps.ContentWidth()); err != nil {
			deps.ReportReflowError(err)
		}
	}
	deps.RepaintEmpty()
}

type ExtendSelectionSession interface {
	SelectionBounds() (frame.Rect, bool)
	ExtendSelectionByKey(dir SelectDirection) bool
}

func ExecuteExtendDocumentSelection(session ExtendSelectionSession, key rune, damage func(oldR frame.Rect, oldOK bool) frame.Rect, repaint func(frame.Rect)) bool {
	dir, ok := SelectDirectionForKey(key)
	if !ok {
		return false
	}
	oldR, oldOK := session.SelectionBounds()
	if !session.ExtendSelectionByKey(dir) {
		return false
	}
	repaint(damage(oldR, oldOK))
	return true
}
