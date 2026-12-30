package browser

type ContextMenuSession interface {
	HitTestLink(x, y float32) string
	HitTestImage(x, y float32) string
	SelectionText() string
	FocusedEditable() bool
	FocusedText() string
}

type ContextMenuShowDeps struct {
	BuildItems func(linkURL, imageURL, selText, focusedText string, isEditable, canBack, canForward bool) []ContextMenuItem
	WindowSize func() (int32, int32)
	Show       func(items []ContextMenuItem, winW, winH int32)
}

func ExecuteContextMenuShow(session ContextMenuSession, tabURL string, docX, docY float32, canBack, canForward bool, deps ContextMenuShowDeps) {
	linkURL := session.HitTestLink(docX, docY)
	if linkURL != "" {
		linkURL = ResolveHref(tabURL, linkURL)
	}
	imageURL := session.HitTestImage(docX, docY)
	if imageURL != "" {
		imageURL = ResolveHref(tabURL, imageURL)
	}
	selText := session.SelectionText()
	isEditable := session.FocusedEditable()
	focusedText := session.FocusedText()
	items := deps.BuildItems(linkURL, imageURL, selText, focusedText, isEditable, canBack, canForward)
	winW, winH := deps.WindowSize()
	deps.Show(items, winW, winH)
}

func ContextMenuWindowSize(contentW, contentH, scale int32, chromeW int, hasChrome bool, outH int, hasOut bool) (int32, int32) {
	winW := contentW * scale
	winH := contentH * scale
	if hasChrome {
		winW = int32(chromeW)
	}
	if hasOut {
		winH = int32(outH)
	}
	return winW, winH
}
