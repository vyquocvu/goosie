package dom

import "strings"

func InputValueMode(typ string) bool {
	switch strings.ToLower(typ) {
	case "hidden", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return false
	default:
		return true
	}
}

func (n *Node) inputTypeAttributeChanged(oldType, newType, oldValue string) {
	if n == nil || n.Data != "input" {
		return
	}
	wasValueMode := InputValueMode(oldType)
	isValueMode := InputValueMode(newType)
	switch {
	case wasValueMode && !isValueMode && !strings.EqualFold(newType, "file") && oldValue != "":
		n.SetAttribute("value", oldValue)
	case !wasValueMode && isValueMode:
		n.InputValueDirty = false
		n.SyncInputControlValueFromAttribute()
	case !strings.EqualFold(oldType, "file") && strings.EqualFold(newType, "file"):
		n.InputValue = ""
	}
}

func (n *Node) InputControlValue() string {
	if n == nil {
		return ""
	}
	if n.Data == "textarea" {
		if n.InputValueInitialized {
			return n.InputValue
		}
		return normalizeTextareaValue(n.TextContent())
	}
	if n.Data != "input" {
		value, _ := n.NullAttribute("value")
		return value
	}
	typeValue, _ := n.NullAttribute("type")
	typ := strings.ToLower(typeValue)
	if !InputValueMode(typ) {
		if value, ok := n.NullAttribute("value"); ok {
			return value
		}
		if typ == "checkbox" || typ == "radio" {
			return "on"
		}
		return ""
	}
	if n.InputValueInitialized {
		return n.InputValue
	}
	value, _ := n.NullAttribute("value")
	return value
}

func (n *Node) InputChecked() bool {
	if n == nil || n.Data != "input" {
		return false
	}
	if !n.InputCheckednessInitialized {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
	return n.InputCheckedness
}

func (n *Node) SetInputChecked(checked, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || n.Data != "input" {
		return
	}
	if !n.InputCheckednessInitialized {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
	n.InputCheckedness = checked
	if dirty {
		n.InputCheckednessDirty = true
	}
}

func (n *Node) ResetInputChecked() {
	if n == nil || n.Data != "input" {
		return
	}
	n.InputCheckedness = n.HasAttribute("checked")
	n.InputCheckednessInitialized = true
	n.InputCheckednessDirty = false
}

func (n *Node) syncInputCheckednessFromAttribute() {
	if n != nil && n.Data == "input" && !n.InputCheckednessDirty {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
}

func (n *Node) OptionSelected() bool {
	if n == nil || n.Data != "option" {
		return false
	}
	if !n.OptionSelectednessInitialized {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
	}
	return n.OptionSelectedness
}

func (n *Node) SetOptionSelected(selected, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || n.Data != "option" {
		return
	}
	if !n.OptionSelectednessInitialized {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
	}
	n.OptionSelectedness = selected
	if dirty {
		n.OptionSelectednessDirty = true
	}
	if selected {
		if owner := NearestSelect(n); owner != nil {
			owner.SelectNoSelection = false
		}
		if owner := NearestSelect(n); owner != nil && !owner.HasAttribute("multiple") {
			for _, option := range SelectOptions(owner) {
				if option != n {
					option.setOptionSelectedness(false)
				}
			}
		}
	} else if dirty {
		if owner := NearestSelect(n); owner != nil {
			anySelected := false
			for _, option := range SelectOptions(owner) {
				anySelected = anySelected || option.OptionSelected()
			}
			owner.SelectNoSelection = !anySelected
		}
	}
}

func (n *Node) setOptionSelectedness(selected bool) {
	if n != nil && n.Data == "option" {
		n.OptionSelectedness = selected
		n.OptionSelectednessInitialized = true
	}
}

func (n *Node) ResetOptionSelectedness() {
	if n == nil || n.Data != "option" {
		return
	}
	n.OptionSelectedness = n.HasAttribute("selected")
	n.OptionSelectednessInitialized = true
	n.OptionSelectednessDirty = false
}

func (n *Node) syncOptionSelectednessFromAttribute() {
	if n != nil && n.Data == "option" && !n.OptionSelectednessDirty {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
		if owner := NearestSelect(n); owner != nil {
			if n.OptionSelectedness {
				owner.SelectNoSelection = false
			}
			NormalizeSelectSelectedness(owner)
		}
	}
}

func (n *Node) OptionDisabled() bool {
	if n == nil || n.Data != "option" {
		return false
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "optgroup" && parent.HasAttribute("disabled") {
			return true
		}
		if parent.Data == "select" {
			break
		}
	}
	return n.HasAttribute("disabled")
}

func IsDisabledByFieldset(node *Node) bool {
	if node == nil || !node.Element() || node.Namespace != NSHTML {
		return false
	}
	if !node.FormAssociatedCustomElement {
		switch node.Data {
		case "button", "fieldset", "input", "select", "textarea":
		default:
			return false
		}
	}
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Namespace != NSHTML || parent.Data != "fieldset" || !parent.HasAttribute("disabled") {
			continue
		}
		var firstLegend *Node
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Namespace == NSHTML && child.Data == "legend" {
				firstLegend = child
				break
			}
		}
		insideFirstLegend := false
		for current := node; current != nil && current != parent; current = current.Parent {
			if current == firstLegend {
				insideFirstLegend = true
				break
			}
		}
		if !insideFirstLegend {
			return true
		}
	}
	return false
}

func IsFormControlDisabled(node *Node) bool {
	return node != nil && (node.HasAttribute("disabled") || IsDisabledByFieldset(node))
}

func IsDisableableFormControl(node *Node) bool {
	if node == nil || !node.Element() || node.Namespace != NSHTML {
		return false
	}
	if node.FormAssociatedCustomElement {
		return true
	}
	switch node.Data {
	case "button", "input", "select", "textarea":
		return true
	}
	return false
}
