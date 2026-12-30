package browser

import "github.com/vyquocvu/goosie/internal/frame"

type TabBarPressAction uint8

const (
	TabBarPressNone TabBarPressAction = iota
	TabBarPressChevronLeft
	TabBarPressChevronRight
	TabBarPressCloseTab
	TabBarPressSwitchTab
	TabBarPressNewTab
)

func ClassifyTabBarPress(lp frame.Point, leftRect, rightRect frame.Rect, hasChevrons bool, tabRects, closeRects []frame.Rect, newTabRect frame.Rect) (TabBarPressAction, int) {
	if hasChevrons {
		if PointInRect(leftRect, lp.X, lp.Y) {
			return TabBarPressChevronLeft, -1
		}
		if PointInRect(rightRect, lp.X, lp.Y) {
			return TabBarPressChevronRight, -1
		}
	}
	for i, r := range tabRects {
		if PointInRect(r, lp.X, lp.Y) {
			if i < len(closeRects) && PointInRect(closeRects[i], lp.X, lp.Y) {
				return TabBarPressCloseTab, i
			}
			return TabBarPressSwitchTab, i
		}
	}
	if PointInRect(newTabRect, lp.X, lp.Y) {
		return TabBarPressNewTab, -1
	}
	return TabBarPressNone, -1
}

type TabBarPressExecDeps struct {
	ScrollLeft     func()
	ScrollRight    func()
	CloseTab       func(idx int)
	SwitchAndTrack func(idx int)
	NewTab         func()
}

func ExecuteTabBarPress(action TabBarPressAction, idx int, deps TabBarPressExecDeps) {
	switch action {
	case TabBarPressChevronLeft:
		deps.ScrollLeft()
	case TabBarPressChevronRight:
		deps.ScrollRight()
	case TabBarPressCloseTab:
		deps.CloseTab(idx)
	case TabBarPressSwitchTab:
		deps.SwitchAndTrack(idx)
	case TabBarPressNewTab:
		deps.NewTab()
	}
}
