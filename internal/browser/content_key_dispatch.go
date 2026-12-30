package browser

import "github.com/vyquocvu/goosie/internal/dom"

type ContentKeySession interface {
	KeyDownCancelled(key string, shift, ctrl, alt, meta bool) bool
	Composing() bool
	FocusedEditable() bool
	FocusedSelect() *dom.Node
	Focused() *dom.Node
	KeyDefaultAction(key string, shift bool) bool
}

type ContentKeyDispatchDeps struct {
	MediaKey           func() bool
	ExtendSelection    func() bool
	ScrollContentKey   func() bool
	ScrollContentArrow func() bool
	Repaint            func()
}

func DispatchContentKeyPreEdit(session ContentKeySession, keyName string, key rune, shift, ctrl, alt, meta bool, deps ContentKeyDispatchDeps) bool {
	cmd := ctrl || meta
	if session.KeyDownCancelled(keyName, shift, ctrl, alt, meta) {
		return true
	}
	if session.Composing() && IsComposingSwallowedKeyName(keyName) {
		return true
	}
	if !cmd && deps.MediaKey != nil && deps.MediaKey() {
		return true
	}
	if !cmd && shift && !session.FocusedEditable() && session.FocusedSelect() == nil {
		if deps.ExtendSelection != nil && deps.ExtendSelection() {
			return true
		}
	}
	if !cmd && !session.FocusedEditable() && session.FocusedSelect() == nil {
		if deps.ScrollContentKey != nil && deps.ScrollContentKey() {
			return true
		}
	} else if !cmd && (key == KeyPageUp || key == KeyPageDown) {
		focused := session.Focused()
		hasFocused := focused != nil
		tag, typeAttr := "", ""
		if hasFocused {
			tag, typeAttr = focused.Data, focused.GetAttribute("type")
		}
		if BlockPageKeyForNonRange(hasFocused, tag, typeAttr) {
			return true
		}
	}
	if !cmd && !session.FocusedEditable() && session.FocusedSelect() == nil {
		if IsArrowKeyCode(key) {
			if session.KeyDefaultAction(keyName, shift) {
				deps.Repaint()
				return true
			}
			if deps.ScrollContentArrow != nil && deps.ScrollContentArrow() {
				return true
			}
		}
	}
	return false
}
