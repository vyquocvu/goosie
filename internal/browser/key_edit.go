package browser

import "strings"

type EditKind uint8

const (
	EditKindLeft EditKind = iota
	EditKindRight
	EditKindUp
	EditKindDown
	EditKindHome
	EditKindEnd
	EditKindPageUp
	EditKindPageDown
	EditKindBackspace
	EditKindDelete
	EditKindEnter
	EditKindEscape
	EditKindRune
)

func EditKindForKey(key rune) (EditKind, bool) {
	switch {
	case key == 0xF702:
		return EditKindLeft, true
	case key == 0xF703:
		return EditKindRight, true
	case key == 0xF700:
		return EditKindUp, true
	case key == 0xF701:
		return EditKindDown, true
	case key == 0xF704:
		return EditKindHome, true
	case key == 0xF705:
		return EditKindEnd, true
	case key == KeyPageUp:
		return EditKindPageUp, true
	case key == KeyPageDown:
		return EditKindPageDown, true
	case key == 0x7f || key == '\b':
		return EditKindBackspace, true
	case key == 0xF728:
		return EditKindDelete, true
	case key == '\r' || key == '\n':
		return EditKindEnter, true
	case key == 0x1b:
		return EditKindEscape, true
	case key >= 0x20:
		return EditKindRune, true
	}
	return 0, false
}

func IsArrowKeyCode(key rune) bool {
	switch key {
	case 0xF700, 0xF701, 0xF702, 0xF703:
		return true
	}
	return false
}

func ShouldActivateFocused(key rune, activatable, spaceActivatable bool) bool {
	enter := key == '\r' || key == '\n'
	space := key == ' '
	return (enter && activatable) || (space && spaceActivatable)
}

func BlockPageKeyForNonRange(hasFocused bool, tag, typeAttr string) bool {
	return !hasFocused || tag != "input" || !strings.EqualFold(typeAttr, "range")
}

type CmdShortcut uint8

const (
	CmdShortcutNone CmdShortcut = iota
	CmdShortcutPaste
	CmdShortcutSelectAll
	CmdShortcutCopy
	CmdShortcutCut
)

func ClassifyCmdShortcut(key rune) CmdShortcut {
	switch key {
	case 'v', 'V':
		return CmdShortcutPaste
	case 'a', 'A':
		return CmdShortcutSelectAll
	case 'c', 'C':
		return CmdShortcutCopy
	case 'x', 'X':
		return CmdShortcutCut
	}
	return CmdShortcutNone
}
