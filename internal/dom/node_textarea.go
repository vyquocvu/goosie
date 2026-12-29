package dom

import "strings"

func (n *Node) TextareaSubmissionValue() string {
	if n == nil || n.Data != "textarea" {
		return ""
	}
	value := n.InputControlValue()
	if !strings.EqualFold(n.GetAttribute("wrap"), "hard") {
		return value
	}
	runes := []rune(value)
	width := parseTextareaPositiveAttribute(n.GetAttribute("cols"), 20, len(runes)+1)
	var out strings.Builder
	out.Grow(len(value) + len(runes)/width)
	column := 0
	for i, r := range runes {
		out.WriteRune(r)
		if r == '\n' {
			column = 0
			continue
		}
		column++
		if column == width && i+1 < len(runes) && runes[i+1] != '\n' {
			out.WriteByte('\n')
			column = 0
		}
	}
	return out.String()
}

func (n *Node) TextareaCols() int {
	if n == nil || n.Data != "textarea" {
		return 20
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("cols"), 20, 4096)
}

func (n *Node) TextareaRows() int {
	if n == nil || n.Data != "textarea" {
		return 2
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("rows"), 2, 4096)
}

func (n *Node) InputSize() int {
	if n == nil || !n.Element() || n.Namespace != NSHTML || n.Data != "input" {
		return 20
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("size"), 20, 4096)
}

func parseTextareaPositiveAttribute(attribute string, fallback, ceiling int) int {
	input := strings.TrimLeft(attribute, " \t\n\r\f")
	if input == "" {
		return fallback
	}
	if input[0] == '+' {
		input = input[1:]
	}
	if input == "" || input[0] < '0' || input[0] > '9' {
		return fallback
	}
	value := 0
	for i := 0; i < len(input) && input[i] >= '0' && input[i] <= '9'; i++ {
		digit := int(input[i] - '0')
		if value > (ceiling-digit)/10 {
			return ceiling
		}
		value = value*10 + digit
	}
	if value == 0 {
		return fallback
	}
	if value > ceiling {
		return ceiling
	}
	return value
}

func (n *Node) SetInputControlValue(value string, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || (n.Data != "input" && n.Data != "textarea") ||
		(n.Data == "input" && !InputValueMode(n.GetAttribute("type"))) {
		return
	}
	if n.Data == "textarea" {
		value = normalizeTextareaValue(value)
	}
	n.InputValue = value
	n.InputBadInput = false
	n.InputUserEditValue = ""
	n.InputUserEditValueActive = false
	n.InputValueType = strings.ToLower(n.GetAttribute("type"))
	n.InputValueMultiple = n.HasAttribute("multiple")
	n.InputValueInitialized = true
	if dirty {
		n.InputValueDirty = true
	}
}

func (n *Node) SyncInputControlValueFromAttribute() {
	if n == nil || n.InputValueDirty {
		return
	}
	if n.Data == "textarea" {
		n.InputValue = normalizeTextareaValue(n.TextContent())
		n.InputValueInitialized = true
		return
	}
	if n.Data != "input" {
		return
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	value := n.GetAttribute("value")
	if !n.HasAttribute("value") && (typ == "checkbox" || typ == "radio") {
		value = "on"
	}
	n.InputValue = value
	n.InputValueType = typ
	n.InputValueMultiple = n.HasAttribute("multiple")
	n.InputValueInitialized = true
}

func (n *Node) ResetInputControlValue() {
	if n == nil || (n.Data != "input" && n.Data != "textarea") {
		return
	}
	n.InputValueDirty = false
	n.ValueChangedByUser = false
	n.SyncInputControlValueFromAttribute()
}

func (n *Node) OutputDefaultValue() string {
	if n == nil || n.Data != "output" {
		return ""
	}
	if n.OutputDefaultValueOverrideSet {
		return n.OutputDefaultValueOverride
	}
	return n.TextContent()
}

func (n *Node) ResetOutputControlValue() string {
	if n == nil || n.Data != "output" {
		return ""
	}
	value := n.OutputDefaultValue()
	n.OutputDefaultValueOverride = ""
	n.OutputDefaultValueOverrideSet = false
	return value
}

func normalizeTextareaValue(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
}

func (n *Node) SyncTextareaValueFromTextMutation() {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "textarea" {
			if !parent.InputValueDirty {
				parent.SyncInputControlValueFromAttribute()
			}
			return
		}
	}
}
