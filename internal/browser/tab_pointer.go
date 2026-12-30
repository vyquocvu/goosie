package browser

func ExecuteTabDragRelease(isRelease, dragging, isRightButton bool, endDrag func(), releaseHandler func()) bool {
	if !isRelease || !dragging {
		return false
	}
	if isRightButton {
		endDrag()
	} else {
		releaseHandler()
	}
	return true
}

func ExecuteTabBarZone(inTabBar, isPressLeft, isPressRight, isMotionLeft bool, pressLeft func(), pressRight func(), motionLeft func()) bool {
	if !inTabBar {
		return false
	}
	switch {
	case isPressLeft:
		pressLeft()
	case isPressRight:
		pressRight()
	case isMotionLeft:
		motionLeft()
	}
	return true
}

func ExecuteTabBarDrag(hasStrip bool, dx, threshold int32, dragging bool, startDrag func(), moveDrag func()) {
	if !hasStrip {
		return
	}
	if !dragging {
		if dx < threshold {
			return
		}
		startDrag()
		return
	}
	moveDrag()
}

func ExecuteTabBarRelease(dragging, hasStrip bool, endDrag func(), moveTab func() bool, ensureVisibleScroll func()) {
	if !dragging {
		return
	}
	endDrag()
	if !hasStrip {
		return
	}
	if moveTab() {
		ensureVisibleScroll()
	}
}
