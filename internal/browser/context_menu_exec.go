package browser

type ContextMenuActionDeps struct {
	OpenNewTabFollowLink func()
	CopyData             func(data string)
	CopySelection        func()
	Cut                  func()
	Paste                func()
	SelectAll            func()
	SearchGoogle         func(data string)
	Back                 func()
	Forward              func()
	Reload               func()
	ViewSource           func()
	NavigateInternal     func(url string)
	PrintPDF             func()
	NewWindow            func()
}

func ExecuteContextMenuAction(action, data string, deps ContextMenuActionDeps) {
	switch ClassifyContextMenuAction(action) {
	case ContextMenuOpenNewTab, ContextMenuOpenImageTab:
		deps.OpenNewTabFollowLink()
	case ContextMenuCopyLink, ContextMenuCopyImage:
		deps.CopyData(data)
	case ContextMenuCopy:
		if data != "" {
			deps.CopyData(data)
		} else {
			deps.CopySelection()
		}
	case ContextMenuCut:
		deps.Cut()
	case ContextMenuPaste:
		deps.Paste()
	case ContextMenuSelectAll:
		deps.SelectAll()
	case ContextMenuSearchGoogle:
		if data != "" {
			deps.SearchGoogle(data)
		}
	case ContextMenuBack:
		deps.Back()
	case ContextMenuForward:
		deps.Forward()
	case ContextMenuReload:
		deps.Reload()
	case ContextMenuViewSource:
		deps.ViewSource()
	case ContextMenuInspect:
		deps.NavigateInternal("goosie://inspect")
	case ContextMenuBookmarks:
		deps.NavigateInternal("goosie://bookmarks")
	case ContextMenuHistory:
		deps.NavigateInternal("goosie://history")
	case ContextMenuDownloads:
		deps.NavigateInternal("goosie://downloads")
	case ContextMenuSettings:
		deps.NavigateInternal("goosie://settings")
	case ContextMenuPrintPDF:
		deps.PrintPDF()
	case ContextMenuNewWindow:
		deps.NewWindow()
	}
}
