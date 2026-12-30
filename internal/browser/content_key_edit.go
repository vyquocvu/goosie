package browser

import "github.com/vyquocvu/goosie/internal/dom"

type ContentKeyEditSession interface {
	FocusedSelect() *dom.Node
	MoveSelect(kind EditKind) bool
	KeyPressCancelled(key string, shift, ctrl, alt, meta bool) bool
	EditWithShift(kind EditKind, key rune, shift bool) bool
}

type ContentKeyEditDeps struct {
	Reflow          func()
	Repaint         func()
	DrainNavigation func() bool
	SetIMEOff       func()
}

func DispatchContentKeyEdit(session ContentKeyEditSession, key rune, keyName string, shift, ctrl, alt, meta bool, deps ContentKeyEditDeps) bool {
	kind, ok := EditKindForKey(key)
	if !ok {
		return false
	}
	if session.FocusedSelect() != nil && session.MoveSelect(kind) {
		deps.Reflow()
		deps.Repaint()
		return true
	}
	if session.KeyPressCancelled(keyName, shift, ctrl, alt, meta) {
		return true
	}
	changed := session.EditWithShift(kind, key, shift)
	if deps.DrainNavigation != nil && deps.DrainNavigation() {
		return true
	}
	if changed {
		if kind == EditKindEscape && deps.SetIMEOff != nil {
			deps.SetIMEOff()
		}
		deps.Reflow()
	}
	deps.Repaint()
	return true
}
