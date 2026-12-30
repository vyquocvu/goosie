package browser

import "github.com/vyquocvu/goosie/internal/dom"

type CmdShortcutSession interface {
	Focused() *dom.Node
	SelectAll() bool
	FocusedEditable() bool
	PasteData(text, html string) bool
	SelectAllInFocus() bool
	CopySelectionData() (string, string)
	CutSelectionData() (string, string, bool)
}

type CmdShortcutDeps struct {
	Clipboard func() any
	Repaint   func()
	Reflow    func()
}

func DispatchCmdShortcuts(session CmdShortcutSession, key rune, isCmd bool, deps CmdShortcutDeps) (handled bool, consumed bool) {
	if session.Focused() == nil {
		if isCmd && (key == 'a' || key == 'A') {
			if session.SelectAll() {
				deps.Repaint()
				return true, true
			}
		}
		return false, true
	}
	if !isCmd {
		return false, false
	}
	switch ClassifyCmdShortcut(key) {
	case CmdShortcutPaste:
		if session.FocusedEditable() {
			if cb := deps.Clipboard(); cb != nil {
				if clip, ok := cb.(interface{ Read() string }); ok {
					clipText := clip.Read()
					clipHTML := ""
					if rich, ok := cb.(interface{ ReadHTML() string }); ok {
						clipHTML = rich.ReadHTML()
					}
					if clipText != "" || clipHTML != "" {
						if session.PasteData(clipText, clipHTML) {
							deps.Reflow()
							deps.Repaint()
							return true, true
						}
					}
				}
			}
		}
	case CmdShortcutSelectAll:
		if session.SelectAllInFocus() {
			deps.Repaint()
			return true, true
		}
	case CmdShortcutCopy:
		if cb := deps.Clipboard(); cb != nil {
			if txt, html := session.CopySelectionData(); txt != "" || html != "" {
				writeClipboard(cb, txt, html)
				return true, true
			}
		}
	case CmdShortcutCut:
		if cb := deps.Clipboard(); cb != nil {
			if txt, html, changed := session.CutSelectionData(); txt != "" || html != "" || changed {
				if txt != "" || html != "" {
					writeClipboard(cb, txt, html)
				}
				if changed {
					deps.Reflow()
				}
				deps.Repaint()
				return true, true
			}
		}
	}
	return false, true
}

func writeClipboard(cb any, txt, html string) {
	if rich, ok := cb.(interface{ WriteRich(string, string) }); ok {
		rich.WriteRich(txt, html)
		return
	}
	if clip, ok := cb.(interface{ Write(string) }); ok {
		clip.Write(txt)
	}
}
