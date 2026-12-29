package engine

import (
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

func (s *Session) MarkUserInput(n *dom.Node) bool {
	if s == nil || n == nil || (n.Data != "input" && n.Data != "textarea") {
		return false
	}
	s.opMu.Lock()
	n.ValueChangedByUser = true
	focused := s.focus == n
	if focused {
		s.focusUserChanged = true
	}
	s.opMu.Unlock()
	return focused
}

func (s *Session) SetMarked(text string) bool {
	s.opMu.Lock()
	host := s.focus
	if !controlEditable(host) && !dom.IsContentEditable(host) {
		s.opMu.Unlock()
		return false
	}
	if controlEditable(host) {
		if s.marked == text {
			s.opMu.Unlock()
			return false
		}
		wasComposing := s.imeComposing
		oldMarked := s.marked
		start := s.caret
		if wasComposing {
			start = s.markedOffset
		}
		s.imeComposing = text != ""
		s.marked = text
		s.markedNode = 0
		s.markedHasNode = false
		s.markedOffset = start
		rt := s.jsRT
		s.opMu.Unlock()
		if rt != nil {
			if !wasComposing && text != "" {
				if !rt.DispatchTrustedCompositionEvent(host, "compositionstart", "") {
					s.opMu.Lock()
					if s.focus == host && s.marked == text {
						s.marked = ""
						s.imeComposing = false
					}
					s.opMu.Unlock()
					return false
				}
			}
			if text != "" || wasComposing {
				rt.DispatchTrustedCompositionEvent(host, "compositionupdate", text)
			}
		}
		if text != "" || wasComposing {
			inputType := "insertCompositionText"
			beforeInputData := &text
			var inputData *string = &text
			if text == "" {
				empty := ""
				beforeInputData = &empty
				inputData = nil
			}
			if rt != nil {
				_ = rt.DispatchTrustedBeforeInputEvent(host, beforeInputData, inputType, true, false)
			}
			s.opMu.Lock()
			current := s.focus == host && s.marked == text && s.imeComposing == (text != "")
			if current {
				s.replaceControlCompositionLocked(host, start, oldMarked, text)
			}
			s.opMu.Unlock()
			if current && rt != nil {
				rt.DispatchTrustedInput(host, inputData, inputType, true)
			}
			if current && text == "" && wasComposing && rt != nil {
				rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
			}
		}
		return true
	}
	wasComposing := s.imeComposing
	oldMarked := s.marked
	nodeID := s.markedNode
	hasNode := s.markedHasNode
	offset := s.markedOffset
	rt := s.jsRT
	s.opMu.Unlock()
	if !wasComposing && rt != nil {
		if node, at, ok := rt.CompositionCaret(host); ok {
			nodeID, offset = node.ID, at
			hasNode = true
		}
	}
	s.opMu.Lock()
	if s.focus != host || s.imeComposing != wasComposing || s.marked != oldMarked || (s.marked == text && s.markedNode == nodeID && s.markedOffset == offset) {
		s.opMu.Unlock()
		return false
	}
	if text == "" {
		s.imeComposing = false
	} else {
		s.imeComposing = true
	}
	s.marked = text
	s.markedNode = nodeID
	s.markedHasNode = hasNode
	s.markedOffset = offset
	rt = s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		if !wasComposing && text != "" {
			if !rt.DispatchTrustedCompositionEvent(host, "compositionstart", "") {
				s.opMu.Lock()
				if s.focus == host && s.marked == text {
					s.marked = ""
					s.markedNode = 0
					s.imeComposing = false
					s.markedHasNode = false
				}
				s.opMu.Unlock()
				return false
			}
		}
		if text != "" || wasComposing {
			rt.DispatchTrustedCompositionEvent(host, "compositionupdate", text)
		}
	}
	if rt != nil && hasNode && (text != "" || wasComposing) {
		inputType := "insertCompositionText"
		beforeInputData := &text
		var inputData *string = &text
		if text == "" {
			empty := ""
			beforeInputData = &empty
			inputData = nil
		}
		_ = rt.DispatchTrustedBeforeInputEvent(host, beforeInputData, inputType, true, false)
		if rt.ReplaceCompositionText(host, nodeID, offset, oldMarked, text) {
			rt.DispatchTrustedInput(host, inputData, inputType, true)
		} else {
			s.opMu.Lock()
			if s.focus == host && s.marked == text {
				s.markedHasNode = false
			}
			s.opMu.Unlock()
		}
	}
	if text == "" && wasComposing && rt != nil {
		rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
	}
	return true
}

func (s *Session) Marked() string {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.marked
}

func (s *Session) CommitText(text string) bool {
	return s.commitTextWithInputType(text, "")
}

func (s *Session) PasteText(text string) bool {
	return s.PasteData(text, "")
}

func (s *Session) PasteData(text, html string) bool {
	s.opMu.Lock()
	host := s.focus
	contentEditable := dom.IsContentEditable(host)
	textControl := textSelectableControl(host)
	rt := s.jsRT
	s.opMu.Unlock()
	if !contentEditable && !textControl || text == "" && (html == "" || !contentEditable) || len(html) > 1<<20 {
		return false
	}
	clipboardData := dom.NewDataTransfer()
	if text != "" {
		clipboardData.SetData("text/plain", text)
	}
	if html != "" {
		clipboardData.SetData("text/html", html)
	}
	clipboardData.SetMode(dom.DataTransferReadOnly)
	clipboardAllowed := dispatchTrustedClipboardEvent(rt, host, "paste", clipboardData)
	clipboardData.Disassociate()
	if !clipboardAllowed {
		return false
	}
	if contentEditable {
		transfer := dom.NewDataTransfer()
		if text != "" {
			transfer.SetData("text/plain", text)
		}
		if html != "" {
			transfer.SetData("text/html", html)
		}
		transfer.SetMode(dom.DataTransferReadOnly)
		if html != "" {
			return s.insertContentEditableHTMLWithDataTransfer(html, transfer)
		}
		return s.insertContentEditableTextWithDataTransfer(text, "insertFromPaste", transfer)
	}
	return s.commitTextWithInputType(text, "insertFromPaste")
}

func (s *Session) CopySelection() string {
	text, _ := s.CopySelectionData()
	return text
}

func (s *Session) CopySelectionData() (string, string) {
	host, rt, text := s.clipboardSelection()
	if host == nil || text == "" {
		return "", ""
	}
	html := s.clipboardSelectionHTML(host, rt)
	data := dom.NewDataTransfer()
	data.SetData("text/plain", text)
	if html != "" {
		data.SetData("text/html", html)
	}
	data.SetMode(dom.DataTransferReadWrite)
	dispatchTrustedClipboardEvent(rt, host, "copy", data)
	plainResult, htmlResult := data.GetData("text/plain"), data.GetData("text/html")
	data.Disassociate()
	return plainResult, htmlResult
}

func (s *Session) CutSelection() (string, bool) {
	text, _, changed := s.CutSelectionData()
	return text, changed
}

func (s *Session) CutSelectionData() (string, string, bool) {
	host, rt, text := s.clipboardSelection()
	if host == nil || text == "" {
		return "", "", false
	}
	html := s.clipboardSelectionHTML(host, rt)
	data := dom.NewDataTransfer()
	data.SetData("text/plain", text)
	if html != "" {
		data.SetData("text/html", html)
	}
	data.SetMode(dom.DataTransferReadWrite)
	accepted := dispatchTrustedClipboardEvent(rt, host, "cut", data)
	clipboardText, clipboardHTML := data.GetData("text/plain"), data.GetData("text/html")
	data.Disassociate()
	if !accepted {
		return clipboardText, clipboardHTML, false
	}
	if controlEditable(host) && textSelectableControl(host) {
		return clipboardText, clipboardHTML, s.deleteTextControlContentWithType(false, "deleteByCut")
	}
	if !dom.IsContentEditable(host) || rt == nil {
		return clipboardText, clipboardHTML, false
	}
	if !rt.DispatchTrustedInputEvent(host, nil, "deleteByCut") {
		return clipboardText, clipboardHTML, false
	}
	script := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||sel.isCollapsed)return false;return document.execCommand("delete",false,null)})()`
	result, err := rt.EvaluateUserInput(script, "deleteByCut")
	return clipboardText, clipboardHTML, err == nil && result == "true"
}

func (s *Session) clipboardSelectionHTML(host *dom.Node, rt *js.Runtime) string {
	if host == nil || rt == nil || !dom.IsContentEditable(host) {
		return ""
	}
	value, err := rt.Evaluate(`(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.rangeCount||!sel.anchorNode||!sel.focusNode||!host.contains(sel.anchorNode)||!host.contains(sel.focusNode))return "";var range=sel.getRangeAt(0),common=range.commonAncestorContainer,holder=document.createElement("div");holder.appendChild(range.cloneContents());var selected=holder.firstChild;if(common.nodeType===3){for(var ancestor=common.parentNode;ancestor&&ancestor!==host;ancestor=ancestor.parentNode){var wrapper=ancestor.cloneNode(false);wrapper.appendChild(selected);selected=wrapper}holder.textContent="";if(selected)holder.appendChild(selected)}return holder.innerHTML})()`)
	if err != nil {
		return ""
	}
	return value
}

func (s *Session) clipboardSelection() (*dom.Node, *js.Runtime, string) {
	s.opMu.Lock()
	s.syncControlSelectionFromRuntimeLocked()
	host, rt := s.focus, s.jsRT
	if textSelectableControl(host) {
		value := []rune(s.controlValue(host))
		start, end, selected := s.controlSelectionBounds(len(value))
		s.opMu.Unlock()
		if selected {
			return host, rt, string(value[start:end])
		}
		return nil, rt, ""
	}
	contentEditable := dom.IsContentEditable(host)
	body := (*dom.Node)(nil)
	if s.Doc != nil {
		body = s.Doc.Body
	}
	s.opMu.Unlock()
	if contentEditable && rt != nil {
		value, err := rt.Evaluate(`(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.rangeCount||!sel.anchorNode||!sel.focusNode||!host.contains(sel.anchorNode)||!host.contains(sel.focusNode))return "";return sel.toString()})()`)
		if err == nil && value != "" {
			return host, rt, value
		}
		return nil, rt, ""
	}
	if s.HasSelection() {
		return body, rt, s.SelectionText()
	}
	return nil, rt, ""
}

func (s *Session) commitTextWithInputType(text, requestedInputType string) bool {
	s.opMu.Lock()
	s.syncControlSelectionFromRuntimeLocked()
	if dom.IsContentEditable(s.focus) {
		host := s.focus
		rt := s.jsRT
		composing := s.imeComposing
		marked := s.marked
		markedNode := s.markedNode
		markedHasNode := s.markedHasNode
		markedOffset := s.markedOffset
		s.marked = ""
		s.markedHasNode = false
		s.imeComposing = false
		s.opMu.Unlock()
		if composing && rt != nil && markedHasNode {
			if text == "" {
				rt.DispatchTrustedCompositionEvent(host, "compositionupdate", "")
				empty := ""
				_ = rt.DispatchTrustedBeforeInputEvent(host, &empty, "insertCompositionText", true, false)
				changed := rt.ReplaceCompositionText(host, markedNode, markedOffset, marked, "")
				if changed {
					rt.DispatchTrustedInput(host, nil, "insertCompositionText", true)
				}
				rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
				return changed
			}
			if !rt.DispatchTrustedBeforeInputEvent(host, &text, "insertFromComposition", true, true) {
				rt.DispatchTrustedCompositionEvent(host, "compositionupdate", "")
				empty := ""
				_ = rt.DispatchTrustedBeforeInputEvent(host, &empty, "insertCompositionText", true, false)
				if rt.ReplaceCompositionText(host, markedNode, markedOffset, marked, "") {
					rt.DispatchTrustedInput(host, nil, "insertCompositionText", true)
				}
				rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
				return false
			}
			changed := rt.ReplaceCompositionText(host, markedNode, markedOffset, marked, text)
			if changed {
				rt.DispatchTrustedInput(host, &text, "insertFromComposition", true)
				rt.DispatchTrustedCompositionEvent(host, "compositionend", text)
			}
			return changed
		}
		inputType := "insertText"
		if composing {
			inputType = "insertFromComposition"
			if rt != nil {
				rt.DispatchTrustedCompositionEvent(host, "compositionend", text)
			}
		}
		return s.insertContentEditableTextWithType(text, inputType)
	}
	if !controlEditable(s.focus) {
		s.opMu.Unlock()
		return false
	}
	host := s.focus
	rt := s.jsRT
	composing := s.imeComposing
	marked := s.marked
	markedStart := s.markedOffset
	added := []rune(text)
	runes := []rune(s.controlValue(host))
	start := s.caret
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	end := start
	if composing {
		start = markedStart
		if start < 0 {
			start = 0
		}
		if start > len(runes) {
			start = len(runes)
		}
		end = start + len([]rune(marked))
		if end > len(runes) {
			end = len(runes)
		}
	} else if selectedStart, selectedEnd, selected := s.controlSelectionBounds(len(runes)); selected {
		start, end = selectedStart, selectedEnd
	}
	baseLength := utf16Length(string(runes[:start]) + string(runes[end:]))
	if max, hasMax := maxLen(host); hasMax && baseLength+utf16Length(text) > max {
		if composing {
			s.replaceControlCompositionLocked(host, markedStart, marked, "")
		}
		s.marked = ""
		s.markedHasNode = false
		s.imeComposing = false
		s.opMu.Unlock()
		if composing && rt != nil {
			rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
		}
		return false
	}
	s.opMu.Unlock()

	inputType := "insertText"
	if composing {
		inputType = "insertFromComposition"
	} else if requestedInputType != "" {
		inputType = requestedInputType
	}
	if text != "" && !dispatchTrustedBeforeInput(rt, host, &text, inputType, composing, true) {
		s.opMu.Lock()
		if s.focus == host {
			if composing {
				s.replaceControlCompositionLocked(host, markedStart, marked, "")
			}
			s.marked = ""
			s.markedHasNode = false
			s.imeComposing = false
		}
		s.opMu.Unlock()
		if composing {
			rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
		}
		return false
	}

	s.opMu.Lock()
	if s.focus != host {
		s.opMu.Unlock()
		return false
	}
	runes = []rune(s.controlValue(host))
	start = s.caret
	if composing {
		start = markedStart
	}
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	end = start
	if composing {
		end += len([]rune(marked))
		if end > len(runes) {
			end = len(runes)
		}
	} else if selectedStart, selectedEnd, selected := s.controlSelectionBounds(len(runes)); selected {
		start, end = selectedStart, selectedEnd
	}
	if s.caret > len(runes) {
		s.caret = len(runes)
	}
	if max, hasMax := maxLen(host); hasMax && utf16Length(string(runes[:start])+text+string(runes[end:])) > max {
		if composing {
			s.replaceControlCompositionLocked(host, markedStart, marked, "")
		}
		s.marked = ""
		s.markedHasNode = false
		s.imeComposing = false
		s.opMu.Unlock()
		if composing && rt != nil {
			rt.DispatchTrustedCompositionEvent(host, "compositionend", "")
		}
		return false
	}
	out := make([]rune, 0, len(runes)-(end-start)+len(added))
	out = append(out, runes[:start]...)
	out = append(out, added...)
	out = append(out, runes[end:]...)
	s.caret = start + len(added)
	s.setControlValue(s.focus, string(out))
	s.controlSelectionActive = false
	s.syncControlSelectionLocked()
	s.marked = ""
	s.markedHasNode = false
	s.imeComposing = false
	s.opMu.Unlock()
	if text != "" {
		dispatchTrustedInput(rt, host, &text, inputType, composing)
	}
	if composing && rt != nil {
		rt.DispatchTrustedCompositionEvent(host, "compositionend", text)
	}
	return true
}
