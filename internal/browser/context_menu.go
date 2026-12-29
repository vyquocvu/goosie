package browser

import (
	"strconv"
	"strings"
)

type ContextMenuItem struct {
	Label     string
	Action    string
	Data      string
	Separator bool
	Disabled  bool
}

func BuildContextMenuItems(linkURL, imageURL, selText, focusedText string, isEditable, canBack, canForward bool) []ContextMenuItem {
	var items []ContextMenuItem

	if linkURL != "" {
		items = append(items, ContextMenuItem{Label: "Open in New Tab", Action: "open_new_tab", Data: linkURL})
		items = append(items, ContextMenuItem{Label: "Copy Link Address", Action: "copy_link", Data: linkURL})
		items = append(items, ContextMenuItem{Separator: true})
	}

	if imageURL != "" {
		items = append(items, ContextMenuItem{Label: "Open Image in New Tab", Action: "open_image_tab", Data: imageURL})
		items = append(items, ContextMenuItem{Label: "Copy Image Address", Action: "copy_image", Data: imageURL})
		items = append(items, ContextMenuItem{Separator: true})
	}

	if selText != "" {
		trimSel := strings.TrimSpace(selText)
		items = append(items, ContextMenuItem{Label: "Copy", Action: "copy", Data: trimSel})
		if len(trimSel) > 0 {
			items = append(items, ContextMenuItem{Label: "Search Google", Action: "search_google", Data: trimSel})
		}
		items = append(items, ContextMenuItem{Separator: true})
	} else if isEditable {
		items = append(items, ContextMenuItem{Label: "Cut", Action: "cut"})
		items = append(items, ContextMenuItem{Label: "Copy", Action: "copy", Data: focusedText})
		items = append(items, ContextMenuItem{Label: "Paste", Action: "paste"})
		items = append(items, ContextMenuItem{Label: "Select All", Action: "select_all"})
		items = append(items, ContextMenuItem{Separator: true})
	}

	items = append(items, ContextMenuItem{Label: "Back", Action: "back", Disabled: !canBack})
	items = append(items, ContextMenuItem{Label: "Forward", Action: "forward", Disabled: !canForward})
	items = append(items, ContextMenuItem{Label: "Reload", Action: "reload"})
	items = append(items, ContextMenuItem{Separator: true})
	items = append(items, ContextMenuItem{Label: "View Page Source", Action: "view_source"})
	items = append(items, ContextMenuItem{Label: "Inspect Element", Action: "inspect"})
	items = append(items, ContextMenuItem{Label: "Print to PDF", Action: "print_pdf"})

	return items
}

func BuildTabContextMenuItems(pinned bool, tabID uint64, tabURL string, tabIndex, tabCount int, canReopen bool) []ContextMenuItem {
	pinLabel := "Pin Tab"
	if pinned {
		pinLabel = "Unpin Tab"
	}
	id := strconv.FormatUint(tabID, 10)
	return []ContextMenuItem{
		{Label: "New Tab", Action: "tab_new"},
		{Separator: true},
		{Label: "Reload", Action: "tab_reload", Data: id, Disabled: tabURL == ""},
		{Label: "Duplicate", Action: "tab_duplicate", Data: id},
		{Label: pinLabel, Action: "tab_toggle_pin", Data: id},
		{Separator: true},
		{Label: "Close Tab", Action: "tab_close", Data: id},
		{Label: "Close Other Tabs", Action: "tab_close_others", Data: id, Disabled: tabCount <= 1},
		{Label: "Close Tabs to the Right", Action: "tab_close_right", Data: id, Disabled: tabIndex >= tabCount-1},
		{Label: "Reopen Closed Tab", Action: "tab_reopen", Data: id, Disabled: !canReopen},
	}
}
