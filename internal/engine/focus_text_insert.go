package engine

import (
	"encoding/json"

	"github.com/vyquocvu/goosie/internal/dom"
)

func maxLen(n *dom.Node) (int, bool) {
	return dom.MaxLength(n)
}

func utf16Length(value string) int {
	return dom.UTF16Length(value)
}

func (s *Session) InsertText(text string) bool {
	s.opMu.Lock()
	s.clearValidationBubbleLocked()
	if dom.IsContentEditable(s.focus) {
		s.opMu.Unlock()
		return s.insertContentEditableText(text)
	}
	defer s.opMu.Unlock()
	if !controlEditable(s.focus) || text == "" {
		return false
	}
	runes := []rune(s.controlValue(s.focus))
	if s.caret > len(runes) {
		s.caret = len(runes)
	}
	start, end, selected := s.controlSelectionBounds(len(runes))
	if !selected {
		start, end = s.caret, s.caret
	}
	added := []rune(text)
	if max, hasMax := maxLen(s.focus); hasMax {
		base := string(runes[:start]) + string(runes[end:])
		avail := max - utf16Length(base)
		if avail <= 0 {
			return false
		}
		if utf16Length(string(added)) > avail {
			for len(added) > 0 && utf16Length(string(added)) > avail {
				added = added[:len(added)-1]
			}
			if len(added) == 0 {
				return false
			}
		}
	}
	out := make([]rune, 0, len(runes)+len(added))
	out = append(out, runes[:start]...)
	out = append(out, added...)
	out = append(out, runes[end:]...)
	s.caret = start + len(added)
	s.controlSelectionActive = false
	s.setControlValue(s.focus, string(out))
	s.syncControlSelectionLocked()
	dom.DispatchEvent(s.focus, dom.NewTrustedEvent("input", true, true))
	return true
}

func (s *Session) insertContentEditableText(text string) bool {
	return s.insertContentEditableTextWithType(text, "insertText")
}

func (s *Session) insertContentEditableTextWithType(text, inputType string) bool {
	return s.insertContentEditableTextWithDataTransfer(text, inputType, nil)
}

func (s *Session) insertContentEditableTextWithDataTransfer(text, inputType string, dataTransfer *dom.DataTransfer) bool {
	if text == "" {
		return false
	}
	s.opMu.Lock()
	rt := s.jsRT
	host := s.focus
	focused := dom.IsContentEditable(host)
	s.opMu.Unlock()
	if rt == nil || !focused {
		return false
	}
	quoted, err := json.Marshal(text)
	if err != nil {
		return false
	}
	accepted := false
	if dataTransfer != nil {
		accepted = rt.DispatchTrustedBeforeInputEventWithDataTransfer(host, nil, inputType, false, true, dataTransfer)
		dataTransfer.Disassociate()
	} else {
		accepted = rt.DispatchTrustedInputEvent(host, &text, inputType)
	}
	if !accepted {
		return false
	}
	beforeText := host.TextContent()
	script := `(function(){var host=document.activeElement;if(!host||!host.isContentEditable)return false;return document.execCommand("insertText",false,` + string(quoted) + `)})()`
	v, evalErr := rt.EvaluateUserInput(script, inputType)
	if evalErr == nil && v != "true" && host.IsConnected() && host.TextContent() == beforeText {
		rt.DispatchTrustedInput(host, &text, inputType, false)
	}
	return evalErr == nil && v == "true"
}

func (s *Session) insertContentEditableHTMLWithDataTransfer(markup string, dataTransfer *dom.DataTransfer) bool {
	if markup == "" || len(markup) > 1<<20 {
		return false
	}
	s.opMu.Lock()
	rt := s.jsRT
	host := s.focus
	focused := dom.IsContentEditable(host)
	s.opMu.Unlock()
	if rt == nil || !focused {
		return false
	}
	if !rt.DispatchTrustedBeforeInputEventWithDataTransfer(host, nil, "insertFromPaste", false, true, dataTransfer) {
		dataTransfer.Disassociate()
		return false
	}
	dataTransfer.Disassociate()
	quoted, err := json.Marshal(markup)
	if err != nil {
		return false
	}
	script := `(function(){var host=document.activeElement;if(!host||!host.isContentEditable)return false;return document.execCommand("insertHTML",false,` + string(quoted) + `)})()`
	result, err := rt.EvaluateUserInput(script, "insertFromPaste")
	return err == nil && result == "true"
}

func (s *Session) FocusedText() string {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.focus == nil {
		return ""
	}
	value := s.controlValue(s.focus)
	if !textSelectableControl(s.focus) || !s.controlSelectionActive {
		return value
	}
	runes := []rune(value)
	start, end, selected := s.controlSelectionBounds(len(runes))
	if !selected {
		return value
	}
	return string(runes[start:end])
}

func (s *Session) FocusedEditable() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return controlEditable(s.focus) || dom.IsContentEditable(s.focus)
}

func (s *Session) SetFocusedText(value string) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if !controlEditable(s.focus) {
		return false
	}
	runes := []rune(value)
	if max, hasMax := maxLen(s.focus); hasMax && utf16Length(value) > max {
		return false
	}
	old := s.controlValue(s.focus)
	s.marked = ""
	s.markedHasNode = false
	s.caret = len(runes)
	s.controlSelectionActive = false
	s.controlSelectionAnchor = s.caret
	s.syncControlSelectionLocked()
	if old == value {
		return false
	}
	s.setControlValue(s.focus, value)
	dom.DispatchEvent(s.focus, dom.NewTrustedEvent("input", true, true))
	return true
}

func (s *Session) SelectAllInFocus() bool {
	s.opMu.Lock()
	focus := s.focus
	rt := s.jsRT
	s.opMu.Unlock()
	if textSelectableControl(focus) {
		return s.SelectAllControl()
	}
	if dom.IsContentEditable(focus) && rt != nil {
		result, err := rt.Evaluate(`(function(){var h=document.activeElement,sel=getSelection();if(h&&h.isContentEditable&&sel){sel.selectAllChildren(h);return true}return false})()`)
		if err == nil && result == "true" {
			return true
		}
	}
	return s.SelectAll()
}

func (s *Session) SelectAllControl() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if !textSelectableControl(s.focus) {
		return false
	}
	runes := []rune(s.controlValue(s.focus))
	s.controlSelectionAnchor = 0
	s.controlSelectionActive = len(runes) > 0
	s.caret = len(runes)
	s.syncControlSelectionLocked()
	return true
}

func (s *Session) controlValue(n *dom.Node) string {
	if n.DataAtom == dom.AtomSelect {
		if option := SelectedOption(n); option != nil {
			return optionValue(option)
		}
		return ""
	}
	if n.DataAtom == dom.AtomOption {
		return optionValue(n)
	}
	if n.DataAtom == dom.AtomTextarea {
		return n.InputControlValue()
	}
	return n.InputControlValue()
}

func (s *Session) replaceControlCompositionLocked(n *dom.Node, start int, oldText, newText string) {
	if !controlEditable(n) {
		return
	}
	runes := []rune(s.controlValue(n))
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	end := start + len([]rune(oldText))
	if end > len(runes) {
		end = len(runes)
	}
	inserted := []rune(newText)
	out := make([]rune, 0, len(runes)-(end-start)+len(inserted))
	out = append(out, runes[:start]...)
	out = append(out, inserted...)
	out = append(out, runes[end:]...)
	s.setControlValue(n, string(out))
	s.caret = start + len(inserted)
	s.markedOffset = start
	if s.jsRT != nil {
		markedEnd := start + len(inserted)
		if markedEnd > len(out) {
			markedEnd = len(out)
		}
		startOffset := utf16Length(string(out[:start]))
		endOffset := startOffset + utf16Length(string(out[start:markedEnd]))
		s.jsRT.SetTextControlSelection(n, startOffset, endOffset, "none")
	}
}

func (s *Session) setControlValue(n *dom.Node, v string) {
	changed := n != nil && s.controlValue(n) != v
	if changed && n == s.focus {
		s.focusUserChanged = true
	}
	if n.DataAtom == dom.AtomTextarea {
		n.SetInputControlValue(v, true)
		n.ValueChangedByUser = true
		if s.jsRT != nil {
			s.jsRT.RefreshInputPatternMismatch(n)
		}
		return
	}
	n.SetInputControlValue(v, true)
	n.ValueChangedByUser = true
	if s.jsRT != nil {
		s.jsRT.RefreshInputPatternMismatch(n)
	}
}
