package css

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func matchesReadWrite(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if n.Namespace == dom.NSHTML && n.Data == "input" {
		if isDisabled(n) || n.HasAttribute("readonly") {
			return false
		}
		switch strings.ToLower(n.GetAttribute("type")) {
		case "", "text", "search", "url", "tel", "email", "password", "date", "month", "week", "time", "datetime-local", "number":
			return true
		default:
			return false
		}
	}
	if n.Namespace == dom.NSHTML && n.Data == "textarea" {
		return !isDisabled(n) && !n.HasAttribute("readonly")
	}
	return dom.IsContentEditable(n)
}

func isConstraintCandidate(n *dom.Node) bool {
	if !isConstraintControl(n) {
		return false
	}
	if isDisabled(n) || n.HasAttribute("readonly") {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Element() && p.Namespace == dom.NSHTML && strings.EqualFold(p.Data, "datalist") {
			return false
		}
	}
	return true
}

func isDefaultCheckedControl(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML || n.Data != "input" {
		return false
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	if typ != "checkbox" && typ != "radio" {
		return false
	}
	return n.HasAttribute("checked")
}

func matchesIndeterminate(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	switch n.Data {
	case "input":
		return strings.EqualFold(n.GetAttribute("type"), "checkbox") && n.InputIndeterminate
	case "progress":
		return !n.HasAttribute("value")
	}
	return false
}

func isConstraintControl(n *dom.Node) bool {
	if n == nil || n.Namespace != dom.NSHTML {
		return false
	}
	if n.FormAssociatedCustomElement {
		return true
	}
	switch n.Data {
	case "textarea", "select":
		return true
	case "input":
		switch strings.ToLower(n.GetAttribute("type")) {
		case "hidden", "button", "reset", "submit", "image":
			return false
		default:
			return true
		}
	default:
		return false
	}
}

func constraintControlInvalid(n *dom.Node) bool {
	if n.FormAssociatedCustomElement {
		return !n.CustomElementValid
	}
	if n.HasAttribute("disabled") || n.HasAttribute("readonly") {
		return false
	}
	if n.CustomValidityMessage != "" || n.PatternMismatch || n.TypeMismatch || n.RangeUnderflow || n.RangeOverflow || n.StepMismatch || dom.IsTooLong(n) || dom.IsTooShort(n) {
		return true
	}
	if !n.HasAttribute("required") {
		return false
	}
	if n.Data == "input" {
		switch strings.ToLower(n.GetAttribute("type")) {
		case "checkbox":
			return !n.InputChecked()
		case "radio":
			name := n.GetAttribute("name")
			root := n
			for root.Parent != nil {
				root = root.Parent
			}
			checked := false
			_ = root.Walk(func(candidate *dom.Node) bool {
				if candidate.Data == "input" && strings.EqualFold(candidate.GetAttribute("type"), "radio") && candidate.GetAttribute("name") == name && candidate.InputChecked() {
					checked = true
					return false
				}
				return true
			})
			return !checked
		case "file":
			return n.InputFileCount == 0
		}
	}
	value := n.InputControlValue()
	if n.Data == "select" {
		value = ""
		for _, option := range dom.SelectOptions(n) {
			if option.OptionSelected() {
				value = option.GetAttribute("value")
				if value == "" {
					value = strings.TrimSpace(option.TextContent())
				}
				break
			}
		}
	}
	return value == ""
}

func constraintControlInRange(n *dom.Node, outOfRange bool) bool {
	if n == nil {
		return false
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	if !isConstraintControl(n) || isDisabled(n) || n.HasAttribute("readonly") || n.Data != "input" || !isRangeLimitedInputType(typ) {
		return false
	}
	limited, out := false, false
	if typ == "number" {
		minAttr, hasMin := n.GetAttribute("min"), n.HasAttribute("min")
		maxAttr, hasMax := n.GetAttribute("max"), n.HasAttribute("max")
		value, valueErr := strconv.ParseFloat(strings.TrimSpace(n.InputControlValue()), 64)
		if hasMin {
			if minimum, minErr := strconv.ParseFloat(strings.TrimSpace(minAttr), 64); minErr == nil {
				limited = true
				if valueErr == nil && value < minimum {
					out = true
				}
			}
		}
		if hasMax {
			if maximum, maxErr := strconv.ParseFloat(strings.TrimSpace(maxAttr), 64); maxErr == nil {
				limited = true
				if valueErr == nil && value > maximum {
					out = true
				}
			}
		}
	} else {
		limited, out = n.RangeLimited, n.RangeUnderflow || n.RangeOverflow
	}
	if !limited {
		return false
	}
	if outOfRange {
		return out
	}
	return !out
}

func isRangeLimitedInputType(typ string) bool {
	switch typ {
	case "number", "date", "month", "week", "time", "datetime-local":
		return true
	default:
		return false
	}
}

func formHasInvalidControl(form *dom.Node) bool {
	if form == nil {
		return false
	}
	invalid := false
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil && !invalid; child = child.NextSibling {
			if isConstraintControl(child) && constraintControlInvalid(child) {
				if form.Data == "fieldset" {
					invalid = true
					return
				}
				owner := child
				if id, hasForm := child.GetAttributeNS("", "form"); hasForm && id != "" && child.Doc != nil {
					owner = child.Doc.ElementByID(id)
				} else {
					for ancestor := child.Parent; ancestor != nil; ancestor = ancestor.Parent {
						if ancestor.Data == "form" {
							owner = ancestor
							break
						}
					}
				}
				if owner == form {
					invalid = true
					return
				}
			}
			walk(child)
		}
	}
	walk(form)
	return invalid
}

func matchesDirectionality(n *dom.Node, argument string) bool {
	want := strings.ToLower(strings.TrimSpace(argument))
	if want != "ltr" && want != "rtl" {
		return false
	}
	return n != nil && n.Directionality() == want
}

func matchesChecked(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch n.Data {
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		return (typ == "checkbox" || typ == "radio") && n.InputChecked()
	case "option":
		if selectNode := dom.NearestSelect(n); selectNode != nil {
			dom.NormalizeSelectSelectedness(selectNode)
		}
		return n.OptionSelected()
	}
	return false
}

func matchesFocusWithin(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if IsFocused(n) {
		return true
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.IsTopLayerElement() {
			continue
		}
		if matchesFocusWithin(child) {
			return true
		}
	}
	return false
}

func isDisableable(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch n.Data {
	case "button", "fieldset", "input", "optgroup", "option", "select", "textarea":
		return true
	default:
		return n.FormAssociatedCustomElement
	}
}

func isDisabled(n *dom.Node) bool {
	if n == nil || !isDisableable(n) {
		return false
	}
	if n.HasAttribute("disabled") {
		return true
	}
	if dom.IsDisabledByFieldset(n) {
		return true
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		switch n.Data {
		case "option":
			switch parent.Data {
			case "optgroup", "select", "fieldset":
				if parent.HasAttribute("disabled") || dom.IsDisabledByFieldset(parent) {
					return true
				}
			}
		case "optgroup":
			switch parent.Data {
			case "select", "fieldset":
				if parent.HasAttribute("disabled") || dom.IsDisabledByFieldset(parent) {
					return true
				}
			}
		}
	}
	return false
}

func placeholderIsShown(n *dom.Node) bool {
	if n == nil || !n.Element() || !n.HasAttribute("placeholder") {
		return false
	}
	switch n.Data {
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		switch typ {
		case "", "text", "password", "email", "tel", "url", "search", "number":
			return n.InputControlValue() == ""
		default:
			return false
		}
	case "textarea":
		return n.InputControlValue() == ""
	default:
		return false
	}
}

func IsPlaceholderShown(n *dom.Node) bool { return placeholderIsShown(n) }

func isDefaultButton(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	if !isSubmitButtonCandidate(n) {
		return false
	}
	form := formOwnerForDefault(n)
	if form == nil {
		return false
	}
	return firstDefaultButtonInForm(form) == n
}

func isSubmitButtonCandidate(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	if n.CustomSubmitBehavior {
		return n.FormAssociatedCustomElement
	}
	switch strings.ToLower(n.Data) {
	case "button":
		typ := strings.ToLower(n.GetAttribute("type"))
		return typ == "" || typ == "submit"
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		return typ == "submit" || typ == "image"
	default:
		return false
	}
}

func formOwnerForDefault(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if id := n.GetAttribute("form"); id != "" && n.Doc != nil {
		if owner := findElementByID(&n.Doc.Node, id); owner != nil && owner.Element() && strings.EqualFold(owner.Data, "form") {
			return owner
		}
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Element() && p.Namespace == dom.NSHTML && strings.EqualFold(p.Data, "form") {
			return p
		}
	}
	return nil
}

func findElementByID(root *dom.Node, id string) *dom.Node {
	if root == nil {
		return nil
	}
	var found *dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil || found != nil {
			return
		}
		if node.Element() && node.GetAttribute("id") == id {
			found = node
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if found != nil {
				return
			}
		}
	}
	walk(root)
	return found
}

func firstDefaultButtonInForm(form *dom.Node) *dom.Node {
	if form == nil {
		return nil
	}
	var found *dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil || found != nil {
			return
		}
		if node.Element() && node != form {
			if isSubmitButtonCandidate(node) && formOwnerForDefault(node) == form {
				found = node
				return
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if found != nil {
				return
			}
		}
	}
	walk(form)
	return found
}
