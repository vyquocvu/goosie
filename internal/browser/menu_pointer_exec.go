package browser

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
)

type MenuPointerDeps struct {
	IsMotion   bool
	IsPress    bool
	ButtonLeft bool
	Pos        frame.Point
	Scale      int32
	Choose     func(item ContextMenuItem)
}

func ExecuteMenuPointer(menu *ContextMenu, deps MenuPointerDeps) bool {
	if menu == nil {
		return false
	}
	visible := menu.IsVisible()
	inside := false
	if visible && deps.IsMotion {
		inside = PointInRect(menu.Rect(), deps.Pos.X, deps.Pos.Y)
	}
	hit := false
	var item ContextMenuItem
	if visible && deps.IsPress {
		item, hit = menu.HitItem(deps.Pos, deps.Scale)
	}
	switch ClassifyMenuPointer(deps.IsMotion, deps.IsPress, visible, inside, hit, deps.ButtonLeft) {
	case MenuMotionUpdate:
		menu.UpdateHover(deps.Pos, deps.Scale)
	case MenuMotionInside:
		menu.UpdateHover(deps.Pos, deps.Scale)
		return true
	case MenuItemChosen:
		menu.Hide()
		if deps.Choose != nil {
			deps.Choose(item)
		}
		return true
	case MenuDismissConsume:
		menu.Hide()
		return true
	case MenuDismissFallthrough:
		menu.Hide()
	}
	return false
}

func RouteContextMenuChosen(item ContextMenuItem, onTabMenuAction func(action, data string), onContextMenuAction func(action, data string)) {
	if strings.HasPrefix(item.Action, "tab_") {
		if onTabMenuAction != nil {
			onTabMenuAction(item.Action, item.Data)
		}
	} else if onContextMenuAction != nil {
		onContextMenuAction(item.Action, item.Data)
	}
}
