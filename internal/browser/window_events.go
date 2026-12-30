package browser

type WindowKeyAction uint8

const (
	WindowKeyProceed WindowKeyAction = iota
	WindowKeyContentDirect
	WindowKeyCancelHandled
	WindowKeyHideContextMenu
	WindowKeyHideMainMenu
	WindowKeyToggleFullscreen
	WindowKeyAddressEdit
)

type WindowKeySnapshot struct {
	IMEHandledNonRelease bool
	IsRelease            bool
	Key                  rune
	CancelDragHandled    bool
	ContextMenuVisible   bool
	MainMenuVisible      bool
	Fullscreen           bool
	FocusAddress         bool
	AddressEditKey       bool
}

func ClassifyWindowKey(s WindowKeySnapshot) WindowKeyAction {
	if s.IMEHandledNonRelease || s.IsRelease {
		return WindowKeyContentDirect
	}
	if s.Key == 0x1B && s.CancelDragHandled {
		return WindowKeyCancelHandled
	}
	if s.Key == 0x1B && s.ContextMenuVisible {
		return WindowKeyHideContextMenu
	}
	if s.Key == 0x1B && s.MainMenuVisible {
		return WindowKeyHideMainMenu
	}
	if s.Key == 0x1B && s.Fullscreen {
		return WindowKeyToggleFullscreen
	}
	if s.Key == 0xF70E || s.Key == 0xFFC8 {
		return WindowKeyToggleFullscreen
	}
	if s.FocusAddress && s.AddressEditKey {
		return WindowKeyAddressEdit
	}
	return WindowKeyProceed
}

type ScrollRoute uint8

const (
	ScrollRouteNone ScrollRoute = iota
	ScrollRouteTabStrip
	ScrollRouteContent
)

func ClassifyScrollRoute(posY, tabH, chromeH int32, chromeHidden, hasToolbar, stripOverflow, hasContentScroll bool) ScrollRoute {
	if !chromeHidden && posY < tabH && hasToolbar && stripOverflow {
		return ScrollRouteTabStrip
	}
	if posY >= chromeH && hasContentScroll {
		return ScrollRouteContent
	}
	return ScrollRouteNone
}

type MenuPointerAction uint8

const (
	MenuPassThrough MenuPointerAction = iota
	MenuMotionUpdate
	MenuMotionInside
	MenuItemChosen
	MenuDismissConsume
	MenuDismissFallthrough
)

func ClassifyMenuPointer(isMotion, isPress, visible, inside, hit, buttonLeft bool) MenuPointerAction {
	if !visible {
		return MenuPassThrough
	}
	if isMotion {
		if inside {
			return MenuMotionInside
		}
		return MenuMotionUpdate
	}
	if isPress {
		if hit {
			return MenuItemChosen
		}
		if buttonLeft {
			return MenuDismissConsume
		}
		return MenuDismissFallthrough
	}
	return MenuPassThrough
}
