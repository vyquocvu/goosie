package browser

import (
	"math"
	"time"
)

type WheelSession interface {
	HandleWheel(x, y float32, deltaX, deltaY float64) (remX, remY float64, innerScrolled, prevented bool)
}

type ContentScrollDeps struct {
	DocPoint     func(contentX, contentY int32) (float32, float32)
	ScrollScale  func() float64
	Repaint      func()
	SubmitScroll func(deltaX, deltaY int32, at time.Time)
}

func ExecuteContentScroll(session WheelSession, posX, posY, deltaX, deltaY int32, at time.Time, deps ContentScrollDeps) bool {
	docX, docY := deps.DocPoint(posX, posY)
	scale := deps.ScrollScale()
	dx := float64(deltaX) / scale
	dy := float64(deltaY) / scale
	remX, remY, innerScrolled, prevented := session.HandleWheel(docX, docY, dx, dy)
	if innerScrolled {
		deps.Repaint()
	}
	if prevented || (remX == 0 && remY == 0) {
		return true
	}
	if remX != dx || remY != dy {
		deps.SubmitScroll(int32(math.Round(remX*scale)), int32(math.Round(remY*scale)), at)
		return true
	}
	return false
}

type ContentKeyActionDeps struct {
	IMEHandled      func() bool
	PressModifier   func() bool
	ReleaseModifier func() bool
	ReleaseKey      func() bool
	PressKey        func() bool
}

func ExecuteContentKeyAction(route ContentKeyRoute, deps ContentKeyActionDeps) bool {
	switch route {
	case ContentKeyRouteIMEHandled:
		return deps.IMEHandled()
	case ContentKeyRouteModifierPress:
		return deps.PressModifier()
	case ContentKeyRouteModifierRelease:
		return deps.ReleaseModifier()
	case ContentKeyRouteKeyRelease:
		return deps.ReleaseKey()
	default:
		return deps.PressKey()
	}
}
