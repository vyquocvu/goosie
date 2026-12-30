package browser

func ExecuteScrollContentKey(hasScheduler, hasTab, hasLayer bool, key rune, shift bool, offsetY, viewportH, layerBottomY1 int32, scrollTo func(y int32) bool) bool {
	if !hasScheduler || !hasTab || !hasLayer {
		return false
	}
	targetY, ok := ScrollKeyTargetY(key, shift, offsetY, viewportH, layerBottomY1)
	if !ok {
		return false
	}
	return scrollTo(targetY)
}

func ExecuteScrollContentArrow(hasScheduler, hasTab, hasLayer bool, key rune, step func() int32, offsetX, offsetY int32, scrollToXY func(x, y int32) bool) bool {
	if !hasScheduler || !hasTab || !hasLayer {
		return false
	}
	dx, dy, ok := ArrowScrollDelta(key, step())
	if !ok {
		return false
	}
	return scrollToXY(offsetX+dx, offsetY+dy)
}

func StepFindIndex(idx, count int, backward bool) int {
	if backward {
		idx--
		if idx < 0 {
			idx = count - 1
		}
	} else {
		idx++
		if idx >= count {
			idx = 0
		}
	}
	return idx
}

func ClampFindIndex(idx, count int) int {
	if idx < 0 {
		return 0
	}
	if idx >= count {
		return count - 1
	}
	return idx
}

func MatchScrollY(matchY0, effectiveDPR float32, hasLayer bool, layerBottomY1, viewportH int32) int32 {
	y := int32(matchY0*effectiveDPR) - viewportH/4
	maxY := int32(0)
	if hasLayer {
		maxY = layerBottomY1 - viewportH
	}
	if maxY < 0 {
		maxY = 0
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	return y
}
