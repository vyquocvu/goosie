package browser

import (
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
)

type PointerActionKind uint8

const (
	PointerActionOther PointerActionKind = iota
	PointerActionPress
	PointerActionMotion
	PointerActionRelease
)

type DragSession interface {
	DraggableElementAt(x, y float32) *dom.Node
	StartDrag(x, y float32) bool
	DragTo(x, y float32)
	EndDrag(x, y float32)
	CancelDrag()
	SetUserActivation(bool)
}

type PointerDragGesture struct {
	Source       *dom.Node
	Tab          any
	Session      DragSession
	StartX       int32
	StartY       int32
	Started      bool
	StartAttempt bool
}

type PointerDragDeps struct {
	DocPoint     func(contentX, contentY int32) (float32, float32)
	Repaint      func(tab any)
	ActivateLink func(x, y int32) bool
	FocusClick   func(x, y int32)
	Tab          any
}

func PointerDrag(gesture **PointerDragGesture, action PointerActionKind, contentX, contentY int32, session DragSession, deps PointerDragDeps) bool {
	if session == nil {
		*gesture = nil
		return false
	}
	if g := *gesture; g != nil && action != PointerActionPress {
		session = g.Session
		if session == nil {
			*gesture = nil
			return false
		}
	}
	switch action {
	case PointerActionPress:
		*gesture = nil
		dx, dy := deps.DocPoint(contentX, contentY)
		source := session.DraggableElementAt(dx, dy)
		if source == nil {
			return false
		}
		*gesture = &PointerDragGesture{Source: source, Tab: deps.Tab, Session: session, StartX: contentX, StartY: contentY}
		return true
	case PointerActionMotion:
		g := *gesture
		if g == nil {
			return false
		}
		if !g.Started && !DragThresholdExceeded(g.StartX, g.StartY, contentX, contentY) {
			return true
		}
		if !g.Started && !g.StartAttempt {
			g.StartAttempt = true
			startX, startY := deps.DocPoint(g.StartX, g.StartY)
			if session.DraggableElementAt(startX, startY) == g.Source {
				session.SetUserActivation(true)
				g.Started = session.StartDrag(startX, startY)
				session.SetUserActivation(false)
			}
			if g.Started {
				deps.Repaint(g.Tab)
			}
		}
		if g.Started {
			docX, docY := deps.DocPoint(contentX, contentY)
			session.DragTo(docX, docY)
			deps.Repaint(g.Tab)
		}
		return true
	case PointerActionRelease:
		g := *gesture
		if g == nil {
			return false
		}
		*gesture = nil
		if g.Started {
			docX, docY := deps.DocPoint(contentX, contentY)
			session.EndDrag(docX, docY)
			deps.Repaint(g.Tab)
			return true
		}
		releaseX, releaseY := deps.DocPoint(contentX, contentY)
		if session.DraggableElementAt(releaseX, releaseY) == g.Source {
			if !deps.ActivateLink(g.StartX, g.StartY) {
				deps.FocusClick(g.StartX, g.StartY)
			}
		}
		return true
	}
	return false
}

func CancelPointerDrag(gesture **PointerDragGesture, repaint func(tab any)) bool {
	g := *gesture
	if g == nil {
		return false
	}
	*gesture = nil
	if !g.Started {
		return true
	}
	if g.Session == nil || g.Tab == nil {
		return true
	}
	g.Session.CancelDrag()
	repaint(g.Tab)
	return true
}

type SelectionSession interface {
	Focused() *dom.Node
	SelectionBounds() (frame.Rect, bool)
	SelectAt(x, y float32) bool
	SelectTo(x, y float32) bool
	MoveRangePointerDragAt(x, y float32) bool
	EndRangePointerDragAt(x, y float32) bool
}

type DragSelectDeps struct {
	DocPoint               func(contentX, contentY int32) (float32, float32)
	Repaint                func(frame.Rect)
	SelectionDamage        func(frame.Rect, bool) frame.Rect
	ReflowAfterControlEdit func()
}

func DragSelect(action PointerActionKind, contentX, contentY int32, session SelectionSession, selDrag *bool, deps DragSelectDeps) bool {
	if session == nil {
		return false
	}
	switch action {
	case PointerActionPress:
		if session.Focused() != nil {
			return false
		}
		dx, dy := deps.DocPoint(contentX, contentY)
		oldR, oldOK := session.SelectionBounds()
		changed := session.SelectAt(dx, dy)
		*selDrag = true
		if changed {
			deps.Repaint(deps.SelectionDamage(oldR, oldOK))
		}
		return true
	case PointerActionMotion:
		dx, dy := deps.DocPoint(contentX, contentY)
		if session.MoveRangePointerDragAt(dx, dy) {
			deps.ReflowAfterControlEdit()
			if newR, ok := session.SelectionBounds(); ok {
				deps.Repaint(deps.SelectionDamage(newR, true))
			} else {
				deps.Repaint(frame.Rect{})
			}
			return true
		}
		if !*selDrag {
			return false
		}
		oldR, oldOK := session.SelectionBounds()
		if !session.SelectTo(dx, dy) {
			return true
		}
		deps.Repaint(deps.SelectionDamage(oldR, oldOK))
		return true
	case PointerActionRelease:
		dx, dy := deps.DocPoint(contentX, contentY)
		if session.EndRangePointerDragAt(dx, dy) {
			if newR, ok := session.SelectionBounds(); ok {
				deps.Repaint(deps.SelectionDamage(newR, true))
			} else {
				deps.Repaint(frame.Rect{})
			}
			return true
		}
		wasDragging := *selDrag
		*selDrag = false
		return wasDragging
	}
	return false
}
