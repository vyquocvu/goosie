package browser

type ContextMenuAction uint8

const (
	ContextMenuNone ContextMenuAction = iota
	ContextMenuOpenNewTab
	ContextMenuCopyLink
	ContextMenuOpenImageTab
	ContextMenuCopy
	ContextMenuCut
	ContextMenuPaste
	ContextMenuSelectAll
	ContextMenuSearchGoogle
	ContextMenuBack
	ContextMenuForward
	ContextMenuReload
	ContextMenuViewSource
	ContextMenuInspect
	ContextMenuBookmarks
	ContextMenuHistory
	ContextMenuDownloads
	ContextMenuSettings
	ContextMenuPrintPDF
	ContextMenuNewWindow
	ContextMenuCopyImage
)

func ClassifyContextMenuAction(action string) ContextMenuAction {
	switch action {
	case "open_new_tab":
		return ContextMenuOpenNewTab
	case "copy_link":
		return ContextMenuCopyLink
	case "copy_image":
		return ContextMenuCopyImage
	case "open_image_tab":
		return ContextMenuOpenImageTab
	case "copy":
		return ContextMenuCopy
	case "cut":
		return ContextMenuCut
	case "paste":
		return ContextMenuPaste
	case "select_all":
		return ContextMenuSelectAll
	case "search_google":
		return ContextMenuSearchGoogle
	case "back":
		return ContextMenuBack
	case "forward":
		return ContextMenuForward
	case "reload":
		return ContextMenuReload
	case "view_source":
		return ContextMenuViewSource
	case "inspect":
		return ContextMenuInspect
	case "bookmarks":
		return ContextMenuBookmarks
	case "history":
		return ContextMenuHistory
	case "downloads":
		return ContextMenuDownloads
	case "settings":
		return ContextMenuSettings
	case "print_pdf":
		return ContextMenuPrintPDF
	case "new_window":
		return ContextMenuNewWindow
	}
	return ContextMenuNone
}

type TabContextMenuAction uint8

const (
	TabContextMenuNone TabContextMenuAction = iota
	TabContextMenuNew
	TabContextMenuReopen
	TabContextMenuReload
	TabContextMenuDuplicate
	TabContextMenuTogglePin
	TabContextMenuClose
	TabContextMenuCloseOthers
	TabContextMenuCloseRight
)

func ClassifyTabContextMenuAction(action string) TabContextMenuAction {
	switch action {
	case "tab_new":
		return TabContextMenuNew
	case "tab_reopen":
		return TabContextMenuReopen
	case "tab_reload":
		return TabContextMenuReload
	case "tab_duplicate":
		return TabContextMenuDuplicate
	case "tab_toggle_pin":
		return TabContextMenuTogglePin
	case "tab_close":
		return TabContextMenuClose
	case "tab_close_others":
		return TabContextMenuCloseOthers
	case "tab_close_right":
		return TabContextMenuCloseRight
	}
	return TabContextMenuNone
}
