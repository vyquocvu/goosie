package browser

const (
	KeyPageUp   rune = 0xF706
	KeyPageDown rune = 0xF707
)

func ContentKeyName(key rune) string {
	switch key {
	case '\t':
		return "Tab"
	case '\r', '\n':
		return "Enter"
	case 0xF700:
		return "ArrowUp"
	case 0xF701:
		return "ArrowDown"
	case 0xF702:
		return "ArrowLeft"
	case 0xF703:
		return "ArrowRight"
	case 0xF704:
		return "Home"
	case 0xF705:
		return "End"
	case KeyPageUp:
		return "PageUp"
	case KeyPageDown:
		return "PageDown"
	case 0x7f, '\b':
		return "Backspace"
	case 0xF728:
		return "Delete"
	case 0x1b:
		return "Escape"
	case ' ':
		return " "
	default:
		return string(key)
	}
}

func ModifierKeyForUIEventsCode(code string) (string, string, bool) {
	switch code {
	case "ShiftLeft":
		return "Shift", "ShiftLeft", true
	case "ShiftRight":
		return "Shift", "ShiftRight", true
	case "ControlLeft":
		return "Control", "ControlLeft", true
	case "ControlRight":
		return "Control", "ControlRight", true
	case "AltLeft":
		return "Alt", "AltLeft", true
	case "AltRight":
		return "Alt", "AltRight", true
	case "MetaLeft":
		return "Meta", "MetaLeft", true
	case "MetaRight":
		return "Meta", "MetaRight", true
	}
	return "", "", false
}

type ContentKeyRoute uint8

const (
	ContentKeyRouteKeyPress ContentKeyRoute = iota
	ContentKeyRouteKeyRelease
	ContentKeyRouteModifierPress
	ContentKeyRouteModifierRelease
	ContentKeyRouteIMEHandled
)

func RouteContentKey(imeHandled bool, isRelease bool, keyIsZero bool, hasModifier bool) ContentKeyRoute {
	if imeHandled && !isRelease {
		return ContentKeyRouteIMEHandled
	}
	if keyIsZero && hasModifier {
		if isRelease {
			return ContentKeyRouteModifierRelease
		}
		return ContentKeyRouteModifierPress
	}
	if isRelease {
		return ContentKeyRouteKeyRelease
	}
	return ContentKeyRouteKeyPress
}

func IsComposingSwallowedKeyName(keyName string) bool {
	switch keyName {
	case "Enter", "Backspace", "Delete", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End":
		return true
	}
	return false
}
