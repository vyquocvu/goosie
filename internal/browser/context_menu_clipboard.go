package browser

import "net/url"

func GoogleSearchURL(query string) string {
	return "https://www.google.com/search?q=" + url.QueryEscape(query)
}

func ExecuteOpenNewTabFollowLink(data string, trustForActive func(data string) NavigationTrust, newTab func(), navigate func(url string, trust NavigationTrust)) {
	trust := trustForActive(data)
	newTab()
	if data != "" {
		navigate(data, trust)
	}
}

func ExecuteContextMenuCut(hasTabSession bool, focusedText func() string, writeClipboard func(text string), selectAllControl func(), insertText func(text string), repaint func()) {
	if !hasTabSession {
		return
	}
	txt := focusedText()
	writeClipboard(txt)
	selectAllControl()
	insertText("")
	repaint()
}

func ExecuteContextMenuPaste(readClipboard func() string, hasTabSession func() bool, insertText func(text string) bool, reflow func() error, reportReflowError func(err error), repaint func()) {
	text := readClipboard()
	if text == "" {
		return
	}
	if !hasTabSession() {
		return
	}
	if insertText(text) {
		if err := reflow(); err != nil {
			reportReflowError(err)
		}
	}
	repaint()
}

func ExecuteContextMenuSelectAll(hasTabSession bool, focusedEditable func() bool, selectAllControl func(), selectAll func(), repaint func()) {
	if !hasTabSession {
		return
	}
	if focusedEditable() {
		selectAllControl()
	} else {
		selectAll()
	}
	repaint()
}
