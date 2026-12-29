package engine

import (
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
)

func (s *Session) CloseTopmostModalDialog() bool {
	return s.closeTopmostModalDialog()
}

func (s *Session) closeTopmostModalDialog() bool {
	s.opMu.Lock()
	topmost := topmostModalDialog(s.Doc)
	s.opMu.Unlock()
	if topmost == nil {
		return false
	}
	cancelEv := dom.NewTrustedEvent("cancel", false, true)
	if !dom.DispatchEvent(topmost, cancelEv) {
		return false
	}
	s.opMu.Lock()
	if !topmost.IsModal || !topmost.HasAttribute("open") {
		s.opMu.Unlock()
		return true
	}
	topmost.RemoveAttribute("open")
	topmost.IsModal = false
	previous := s.dialogFocusReturnLocked(topmost)
	s.opMu.Unlock()
	if previous != nil {
		s.setFocusedNodeUnlocked(previous)
	}
	s.queueDialogClose(topmost)
	return true
}

func (s *Session) dialogFocusReturnLocked(dialog *dom.Node) *dom.Node {
	if s == nil || dialog == nil {
		return nil
	}
	var previous *dom.Node
	var hasReturnFocus bool
	if s.jsRT != nil {
		previous, hasReturnFocus = s.jsRT.TakeDialogFocusReturn(dialog)
	}
	if !hasReturnFocus {
		return nil
	}
	if previous == nil || !previous.IsConnected() {
		if s.Doc != nil {
			previous = s.Doc.Body
			if previous == nil {
				previous = s.Doc.HTML
			}
		}
	}
	return previous
}

func (s *Session) Edit(action EditAction, r rune) bool {
	return s.EditWithShift(action, r, false)
}

func (s *Session) EditWithShift(action EditAction, r rune, shift bool) bool {
	switch action {
	case EditRune, EditEnter, EditBackspace, EditDelete, EditEscape:
		s.dismissValidationBubble()
	}
	if s.activateFocusedSubmitBehavior(action, r) {
		return true
	}
	if action == EditRune || action == EditEnter || action == EditBackspace || action == EditDelete || action == EditLeft || action == EditRight || action == EditHome || action == EditEnd {
		s.opMu.Lock()
		editable := dom.IsContentEditable(s.focus)
		composing := s.imeComposing
		s.opMu.Unlock()
		if action == EditEnter && composing {
			return false
		}
		if editable {
			if action == EditLeft || action == EditRight || action == EditHome || action == EditEnd {
				s.moveContentEditableCaret(action)
				return false
			}
			if action == EditBackspace {
				return s.deleteContentEditable(false)
			}
			if action == EditDelete {
				return s.deleteContentEditable(true)
			}
			if action == EditEnter {
				inputType := "insertParagraph"
				if shift {
					inputType = "insertLineBreak"
				}
				return s.insertContentEditableTextWithType("\n", inputType)
			}
			if r < 0x20 {
				return false
			}
			return s.insertContentEditableText(string(r))
		}
	}
	if action == EditRune || action == EditBackspace || action == EditDelete || action == EditEnter {
		s.opMu.Lock()
		s.syncControlSelectionFromRuntimeLocked()
		host := s.focus
		textControl := textSelectableControl(host)
		textarea := host != nil && host.DataAtom == dom.AtomTextarea
		s.opMu.Unlock()
		if textControl {
			switch action {
			case EditRune:
				if r >= 0x20 {
					return s.CommitText(string(r))
				}
			case EditEnter:
				if textarea {
					return s.commitTextWithInputType("\n", "insertLineBreak")
				}
			case EditBackspace:
				return s.deleteTextControlContent(false)
			case EditDelete:
				return s.deleteTextControlContent(true)
			}
		}
	}
	if action == EditRune || action == EditBackspace || action == EditDelete {
		s.opMu.Lock()
		if segmentedInputType(s.focus) != "" {
			changed, events := s.editSegmentedControlLocked(action, r)
			s.opMu.Unlock()
			dispatchTrustedEvents(events)
			return changed
		}
		s.opMu.Unlock()
	}
	if action == EditEnter {
		s.opMu.Lock()
		s.syncControlSelectionFromRuntimeLocked()
		host := s.focus
		var form *dom.Node
		if controlEditable(host) && host.DataAtom == dom.AtomInput && !isRangeInput(host) {
			form = FindForm(host)
		}
		s.opMu.Unlock()
		if form != nil {
			submitter := FirstSubmitButton(form)
			if submitter != nil && dom.IsFormControlDisabled(submitter) {
				return true
			}
			if submitter != nil && submitter.CustomSubmitBehavior {
				s.opMu.Lock()
				rt := s.jsRT
				s.opMu.Unlock()
				if rt != nil {
					rt.ActivateSubmitBehavior(submitter)
				}
				return true
			}
			s.submitForm(form, submitter)
			return true
		}
	}
	if action == EditEscape {
		return s.editEscape()
	}
	s.opMu.Lock()
	changed, events := s.editControlLocked(action, r, shift)
	s.opMu.Unlock()
	dispatchTrustedEvents(events)
	switch action {
	case EditLeft, EditRight, EditHome, EditEnd:
		s.revealTextControlCaret()
	}
	return changed
}

func (s *Session) activateFocusedSubmitBehavior(action EditAction, r rune) bool {
	if action != EditEnter && !(action == EditRune && r == ' ') {
		return false
	}
	s.opMu.Lock()
	focused := s.focus
	rt := s.jsRT
	s.opMu.Unlock()
	if focused == nil || !focused.CustomSubmitBehavior || rt == nil {
		return false
	}
	return rt.ActivateSubmitBehavior(focused)
}

func (s *Session) editEscape() bool {
	s.opMu.Lock()
	s.syncControlSelectionFromRuntimeLocked()
	s.opMu.Unlock()
	if s.CloseTopmostAutoPopover() {
		return true
	}
	closedDialog := s.closeTopmostModalDialog()
	s.opMu.Lock()
	if s.focus == nil {
		s.opMu.Unlock()
		return closedDialog
	}
	prev := s.focus
	if s.imeComposing && controlEditable(prev) {
		s.replaceControlCompositionLocked(prev, s.markedOffset, s.marked, "")
	}
	s.focus = nil
	s.focusState.Store(nil)
	s.marked = ""
	s.markedHasNode = false
	s.imeComposing = false
	s.segmentedFocus = nil
	s.noteControlBlur(prev)
	css.SetFocus(prev, false)
	css.SetFocusVisible(prev, false)
	s.opMu.Unlock()
	dom.DispatchEvent(prev, dom.NewTrustedEvent("blur", false, false))
	return true
}

func (s *Session) editControlLocked(action EditAction, r rune, shift bool) (bool, []trustedEvent) {
	s.syncControlSelectionFromRuntimeLocked()
	if isRangeInput(s.focus) {
		return s.adjustRangeLocked(s.focus, action), nil
	}
	if !controlEditable(s.focus) {
		return false, nil
	}
	runes := []rune(s.controlValue(s.focus))
	if s.caret > len(runes) {
		s.caret = len(runes)
	}
	selectionStart, selectionEnd, hasSelection := s.controlSelectionBounds(len(runes))
	insert := func(text string) bool {
		added := []rune(text)
		start, end := s.caret, s.caret
		if hasSelection {
			start, end = selectionStart, selectionEnd
		}
		candidate := string(runes[:start]) + text + string(runes[end:])
		if max, hasMax := maxLen(s.focus); hasMax && utf16Length(candidate) > max {
			return false
		}
		out := make([]rune, 0, len(runes)+len(added))
		out = append(out, runes[:start]...)
		out = append(out, added...)
		out = append(out, runes[end:]...)
		s.caret = start + len(added)
		s.controlSelectionActive = false
		s.setControlValue(s.focus, string(out))
		s.syncControlSelectionLocked()
		return true
	}
	switch action {
	case EditRune:
		if r < 0x20 {
			return false, nil
		}
		if insert(string(r)) {
			return true, []trustedEvent{{s.focus, dom.NewTrustedEvent("input", true, true)}}
		}
		return false, nil
	case EditBackspace:
		if hasSelection {
			out := append([]rune{}, runes[:selectionStart]...)
			out = append(out, runes[selectionEnd:]...)
			s.caret = selectionStart
			s.controlSelectionActive = false
			s.setControlValue(s.focus, string(out))
			s.syncControlSelectionLocked()
			return true, []trustedEvent{{s.focus, dom.NewTrustedEvent("input", true, true)}}
		}
		if s.caret == 0 || len(runes) == 0 {
			return false, nil
		}
		out := append([]rune{}, runes[:s.caret-1]...)
		out = append(out, runes[s.caret:]...)
		s.caret--
		s.controlSelectionActive = false
		s.setControlValue(s.focus, string(out))
		s.syncControlSelectionLocked()
		return true, []trustedEvent{{s.focus, dom.NewTrustedEvent("input", true, true)}}
	case EditDelete:
		if hasSelection {
			out := append([]rune{}, runes[:selectionStart]...)
			out = append(out, runes[selectionEnd:]...)
			s.caret = selectionStart
			s.controlSelectionActive = false
			s.setControlValue(s.focus, string(out))
			s.syncControlSelectionLocked()
			return true, []trustedEvent{{s.focus, dom.NewTrustedEvent("input", true, true)}}
		}
		if s.caret >= len(runes) {
			return false, nil
		}
		out := append([]rune{}, runes[:s.caret]...)
		out = append(out, runes[s.caret+1:]...)
		s.controlSelectionActive = false
		s.setControlValue(s.focus, string(out))
		s.syncControlSelectionLocked()
		return true, []trustedEvent{{s.focus, dom.NewTrustedEvent("input", true, true)}}
	case EditLeft:
		if shift {
			if !s.controlSelectionActive {
				s.controlSelectionAnchor = s.caret
				s.controlSelectionActive = true
			}
			if s.caret > 0 {
				s.caret--
			}
			if s.caret == s.controlSelectionAnchor {
				s.controlSelectionActive = false
			}
		} else if hasSelection {
			s.caret = selectionStart
			s.controlSelectionActive = false
		} else if s.caret > 0 {
			s.caret--
		}
		if !shift {
			s.controlSelectionAnchor = s.caret
		}
		s.syncControlSelectionLocked()
		return false, nil
	case EditRight:
		if shift {
			if !s.controlSelectionActive {
				s.controlSelectionAnchor = s.caret
				s.controlSelectionActive = true
			}
			if s.caret < len(runes) {
				s.caret++
			}
			if s.caret == s.controlSelectionAnchor {
				s.controlSelectionActive = false
			}
		} else if hasSelection {
			s.caret = selectionEnd
			s.controlSelectionActive = false
		} else if s.caret < len(runes) {
			s.caret++
		}
		if !shift {
			s.controlSelectionAnchor = s.caret
		}
		s.syncControlSelectionLocked()
		return false, nil
	case EditHome:
		if shift {
			if !s.controlSelectionActive {
				s.controlSelectionAnchor = s.caret
				s.controlSelectionActive = true
			}
			s.caret = 0
			s.controlSelectionActive = s.caret != s.controlSelectionAnchor
		} else {
			s.caret = 0
			s.controlSelectionActive = false
			s.controlSelectionAnchor = s.caret
		}
		s.syncControlSelectionLocked()
		return false, nil
	case EditEnd:
		if shift {
			if !s.controlSelectionActive {
				s.controlSelectionAnchor = s.caret
				s.controlSelectionActive = true
			}
			s.caret = len(runes)
			s.controlSelectionActive = s.caret != s.controlSelectionAnchor
		} else {
			s.caret = len(runes)
			s.controlSelectionActive = false
			s.controlSelectionAnchor = s.caret
		}
		s.syncControlSelectionLocked()
		return false, nil
	}
	return false, nil
}

func (s *Session) revealTextControlCaret() {
	s.opMu.Lock()
	if s.jsRT == nil || s.focus == nil || !textSelectableControl(s.focus) {
		s.opMu.Unlock()
		return
	}
	host := s.focus
	obj := s.objectFor(host)
	if obj == nil {
		s.opMu.Unlock()
		return
	}
	runes := []rune(s.controlValue(host))
	caret := s.caret
	x0, y0, x1, y1 := obj.ContentRect()
	s.opMu.Unlock()
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	fontSize := int32(16)
	lineHeight := float32(20)
	var slot frame.FontSlot
	if obj.Style != nil {
		if obj.Style.FontSize > 0 {
			fontSize = int32(obj.Style.FontSize)
		}
		slot = obj.Style.FontSlot()
		if obj.Style.LineHeight > 0 {
			lineHeight = obj.Style.LineHeight
		} else {
			lineHeight = float32(fontSize) * 5 / 4
		}
	} else {
		lineHeight = float32(fontSize) * 5 / 4
	}
	advanceOf := func(r rune) int32 {
		if s.metrics != nil {
			return s.metrics.GlyphAdvanceFixed(fontSize, r, slot)
		}
		return fontSize / 2 * 64
	}
	clientW := float64(x1 - x0)
	clientH := float64(y1 - y0)
	if clientW <= 0 || clientH <= 0 {
		return
	}
	lineStart := 0
	linesBefore := 0
	if host.DataAtom == dom.AtomTextarea {
		var linePen int32
		for i := 0; i < caret; i++ {
			if runes[i] == '\n' {
				lineStart = i + 1
				w := float64(linePen) / 64
				count := 1
				if clientW > 0 && w > clientW {
					count = int(w / clientW)
					if float64(count)*clientW < w {
						count++
					}
				}
				linesBefore += count
				linePen = 0
			} else {
				linePen += advanceOf(runes[i])
			}
		}
	}
	var pen int32
	for _, r := range runes[lineStart:caret] {
		pen += advanceOf(r)
	}
	caretX := float64(pen) / 64
	caretY := float64(linesBefore) * float64(lineHeight)
	if host.DataAtom == dom.AtomTextarea && clientW > 0 && caretX >= clientW {
		caretY = float64(linesBefore+int(caretX/clientW)) * float64(lineHeight)
	}
	curLeft := s.jsRT.ElementScrollOffset(host, "scrollLeft")
	newLeft := curLeft
	if caretX < curLeft {
		newLeft = caretX
	} else if caretX > curLeft+clientW {
		newLeft = caretX - clientW
	}
	if newLeft != curLeft {
		s.jsRT.SetElementScrollOffset(host, "scrollLeft", newLeft)
	}
	if host.DataAtom != dom.AtomTextarea {
		return
	}
	curTop := s.jsRT.ElementScrollOffset(host, "scrollTop")
	newTop := curTop
	if caretY < curTop {
		newTop = caretY
	} else if caretY > curTop+clientH {
		newTop = caretY - clientH
	}
	if newTop != curTop {
		s.jsRT.SetElementScrollOffset(host, "scrollTop", newTop)
	}
}

func (s *Session) deleteTextControlContent(forward bool) bool {
	return s.deleteTextControlContentWithType(forward, "")
}

func (s *Session) deleteTextControlContentWithType(forward bool, requestedInputType string) bool {
	s.opMu.Lock()
	s.syncControlSelectionFromRuntimeLocked()
	host := s.focus
	if !textSelectableControl(host) {
		s.opMu.Unlock()
		return false
	}
	rt := s.jsRT
	value := []rune(s.controlValue(host))
	caret := s.caret
	if caret < 0 {
		caret = 0
	}
	if caret > len(value) {
		caret = len(value)
	}
	_, _, selected := s.controlSelectionBounds(len(value))
	if !selected && ((forward && caret == len(value)) || (!forward && caret == 0)) {
		s.opMu.Unlock()
		return false
	}
	inputType := requestedInputType
	if inputType == "" {
		inputType = "deleteContentBackward"
		if forward {
			inputType = "deleteContentForward"
		}
	}
	s.opMu.Unlock()

	if !dispatchTrustedBeforeInput(rt, host, nil, inputType, false, true) {
		return false
	}

	s.opMu.Lock()
	if s.focus != host || !textSelectableControl(host) {
		s.opMu.Unlock()
		return false
	}
	runes := []rune(s.controlValue(host))
	if s.caret < 0 {
		s.caret = 0
	}
	if s.caret > len(runes) {
		s.caret = len(runes)
	}
	start, end, selected := s.controlSelectionBounds(len(runes))
	if !selected {
		start, end = s.caret, s.caret
		if forward {
			if end >= len(runes) {
				s.opMu.Unlock()
				return false
			}
			end++
		} else {
			if start <= 0 {
				s.opMu.Unlock()
				return false
			}
			start--
		}
	}
	out := make([]rune, 0, len(runes)-(end-start))
	out = append(out, runes[:start]...)
	out = append(out, runes[end:]...)
	s.setControlValue(host, string(out))
	s.caret = start
	s.controlSelectionActive = false
	s.syncControlSelectionLocked()
	s.opMu.Unlock()

	dispatchTrustedInput(rt, host, nil, inputType, false)
	return true
}
