package engine

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

func dispatchTrustedBeforeInput(rt *js.Runtime, host *dom.Node, data *string, inputType string, composing, cancelable bool) bool {
	if rt != nil {
		return rt.DispatchTrustedBeforeInputEvent(host, data, inputType, composing, cancelable)
	}
	event := dom.NewTrustedInputEvent("beforeinput", true, cancelable, data, inputType, composing)
	return dom.DispatchEvent(host, &event.Event)
}

func dispatchTrustedInput(rt *js.Runtime, host *dom.Node, data *string, inputType string, composing bool) {
	if rt != nil {
		rt.DispatchTrustedInput(host, data, inputType, composing)
		return
	}
	event := dom.NewTrustedInputEvent("input", true, false, data, inputType, composing)
	dom.DispatchEvent(host, &event.Event)
}

func dispatchTrustedClipboardEvent(rt *js.Runtime, host *dom.Node, typ string, data *dom.DataTransfer) bool {
	if rt != nil {
		return rt.DispatchTrustedClipboardEvent(host, typ, data)
	}
	event := dom.NewTrustedClipboardEvent(typ, true, true, data)
	return dom.DispatchEvent(host, &event.Event)
}

func (s *Session) controlSelectionBounds(length int) (int, int, bool) {
	if !s.controlSelectionActive {
		return 0, 0, false
	}
	anchor := s.controlSelectionAnchor
	if anchor < 0 {
		anchor = 0
	}
	if anchor > length {
		anchor = length
	}
	caret := s.caret
	if caret < 0 {
		caret = 0
	}
	if caret > length {
		caret = length
	}
	if anchor == caret {
		return 0, 0, false
	}
	if anchor < caret {
		return anchor, caret, true
	}
	return caret, anchor, true
}

func (s *Session) syncControlSelectionFromRuntimeLocked() {
	if s.jsRT == nil || !textSelectableControl(s.focus) {
		return
	}
	startOffset, endOffset, direction, ok := s.jsRT.TextControlSelection(s.focus)
	if !ok {
		return
	}
	value := s.controlValue(s.focus)
	start := runeIndexForUTF16Offset(value, startOffset)
	end := runeIndexForUTF16Offset(value, endOffset)
	if start == end {
		s.caret = end
		s.controlSelectionAnchor = end
		s.controlSelectionActive = false
		return
	}
	s.controlSelectionActive = true
	if direction == "backward" {
		s.controlSelectionAnchor = end
		s.caret = start
	} else {
		s.controlSelectionAnchor = start
		s.caret = end
	}
}

func runeIndexForUTF16Offset(value string, offset int) int {
	if offset <= 0 {
		return 0
	}
	units, runes := 0, 0
	for _, current := range value {
		width := 1
		if current > 0xFFFF {
			width = 2
		}
		if offset < units+width {
			return runes
		}
		units += width
		runes++
		if units >= offset {
			return runes
		}
	}
	return runes
}

func (s *Session) syncControlSelectionLocked() {
	if s.jsRT == nil || s.focus == nil || !controlEditable(s.focus) {
		return
	}
	runes := []rune(s.controlValue(s.focus))
	caret := s.caret
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	start, end, selected := s.controlSelectionBounds(len(runes))
	if !selected {
		start, end = caret, caret
	}
	startOffset := utf16Length(string(runes[:start]))
	endOffset := utf16Length(string(runes[:end]))
	direction := "none"
	if selected {
		if caret < s.controlSelectionAnchor {
			direction = "backward"
		} else {
			direction = "forward"
		}
	}
	s.jsRT.SetTextControlSelection(s.focus, startOffset, endOffset, direction)
}

func isRangeInput(n *dom.Node) bool {
	return n != nil && n.DataAtom == dom.AtomInput && strings.EqualFold(n.GetAttribute("type"), "range")
}

func (s *Session) adjustRangeLocked(n *dom.Node, action EditAction) bool {
	if n == nil || dom.IsFormControlDisabled(n) {
		return false
	}
	minimum, hasMinimum := parseRangeNumber(n.GetAttribute("min"))
	if !hasMinimum {
		minimum = 0
	}
	maximum, hasMaximum := parseRangeNumber(n.GetAttribute("max"))
	if !hasMaximum {
		maximum = 100
	}
	if maximum < minimum {
		maximum = minimum
	}
	value, valid := parseRangeNumber(n.InputControlValue())
	if !valid {
		value = minimum + (maximum-minimum)/2
	}
	step := float64(1)
	if !strings.EqualFold(n.GetAttribute("step"), "any") {
		if candidate, ok := parseRangeNumber(n.GetAttribute("step")); ok && n.HasAttribute("step") && candidate > 0 {
			step = candidate
		}
	}
	switch action {
	case EditLeft, EditDown:
		value -= step
	case EditRight, EditUp:
		value += step
	case EditPageDown:
		value -= step * 10
	case EditPageUp:
		value += step * 10
	case EditHome:
		value = minimum
	case EditEnd:
		value = maximum
	default:
		return false
	}
	if value < minimum {
		value = minimum
	}
	if value > maximum {
		value = maximum
	}
	next := strconv.FormatFloat(value, 'f', -1, 64)
	if s.jsRT != nil {
		next = s.jsRT.SanitizeInputValue(n, next)
	}
	if next == n.InputControlValue() {
		return false
	}
	s.setControlValue(n, next)
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.DispatchTrustedInput(n, nil, "", false)
	} else {
		event := dom.NewTrustedInputEvent("input", true, false, nil, "", false)
		dom.DispatchEvent(n, &event.Event)
	}
	s.opMu.Lock()
	return true
}

func parseRangeNumber(value string) (float64, bool) {
	number, err := strconv.ParseFloat(value, 64)
	return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func (s *Session) setRangeValueAtLocked(n *dom.Node, x float32) bool {
	if n == nil || dom.IsFormControlDisabled(n) || s.Arena == nil {
		return false
	}
	objectID, ok := s.Arena.ForNode(n.ID)
	if !ok {
		return false
	}
	obj := s.Arena.Get(objectID)
	x0, _, x1, _ := obj.ContentRect()
	left, right := x0+7, x1-7
	if right <= left {
		left, right = x0, x1
	}
	fraction := float64(0.5)
	if right > left {
		fraction = float64(x-left) / float64(right-left)
	}
	if fraction < 0 {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}
	if obj.Style != nil && obj.Style.Direction == "rtl" {
		fraction = 1 - fraction
	}
	minimum, hasMinimum := parseRangeNumber(n.GetAttribute("min"))
	if !hasMinimum {
		minimum = 0
	}
	maximum, hasMaximum := parseRangeNumber(n.GetAttribute("max"))
	if !hasMaximum {
		maximum = 100
	}
	if maximum < minimum {
		maximum = minimum
	}
	value := minimum + (maximum-minimum)*fraction
	if !strings.EqualFold(n.GetAttribute("step"), "any") {
		step := float64(1)
		if parsed, ok := parseRangeNumber(n.GetAttribute("step")); n.HasAttribute("step") && ok && parsed > 0 {
			step = parsed
		}
		base := minimum
		if !hasMinimum {
			if parsed, ok := parseRangeNumber(n.GetAttribute("value")); n.HasAttribute("value") && ok {
				base = parsed
			} else {
				base = 0
			}
		}
		quotient := (value - base) / step
		lower := math.Floor(quotient)
		if quotient-lower >= 0.5 {
			lower++
		}
		value = base + lower*step
		if value < minimum {
			value = minimum
		} else if value > maximum {
			value = maximum
		}
	}
	next := strconv.FormatFloat(value, 'f', -1, 64)
	if s.jsRT != nil {
		next = s.jsRT.SanitizeInputValue(n, next)
	}
	if next == n.InputControlValue() {
		return false
	}
	s.setControlValue(n, next)
	return true
}

func (s *Session) BeginRangePointerDragAt(x, y float32) bool {
	n := s.nodeAt(x, y)
	if !isRangeInput(n) || dom.IsFormControlDisabled(n) {
		return false
	}
	s.FocusControl(x, y)
	s.opMu.Lock()
	s.rangePointerNode = n
	s.rangePointerMoved = false
	changed := s.setRangeValueAtLocked(n, x)
	if changed {
		s.rangePointerMoved = true
	}
	rt := s.jsRT
	s.opMu.Unlock()
	if changed {
		dispatchRangeInput(rt, n)
	}
	return true
}

func (s *Session) MoveRangePointerDragAt(x, y float32) bool {
	s.opMu.Lock()
	n := s.rangePointerNode
	if n == nil {
		s.opMu.Unlock()
		return false
	}
	changed := s.setRangeValueAtLocked(n, x)
	if changed {
		s.rangePointerMoved = true
	}
	rt := s.jsRT
	s.opMu.Unlock()
	if changed {
		dispatchRangeInput(rt, n)
	}
	return true
}

func (s *Session) EndRangePointerDragAt(x, y float32) bool {
	s.opMu.Lock()
	n := s.rangePointerNode
	changed := s.rangePointerMoved
	s.rangePointerNode = nil
	s.rangePointerMoved = false
	s.opMu.Unlock()
	if n == nil {
		return false
	}
	if s.nodeAt(x, y) == n && dom.DispatchEvent(n, dom.NewTrustedEvent("click", true, true)) && changed {
		dom.DispatchEvent(n, dom.NewTrustedEvent("change", true, false))
	}
	return true
}

func dispatchRangeInput(rt *js.Runtime, n *dom.Node) {
	if rt != nil {
		rt.DispatchTrustedInput(n, nil, "", false)
	} else {
		event := dom.NewTrustedInputEvent("input", true, false, nil, "", false)
		dom.DispatchEvent(n, &event.Event)
	}
}
