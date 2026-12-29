package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func IsChecked(n *dom.Node) bool {
	if n == nil {
		return false
	}
	return n.InputChecked()
}

func SetChecked(n *dom.Node, checked bool) {
	if n == nil {
		return
	}
	n.SetInputChecked(checked, true)
}

func IsActivatable(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if n.CustomSubmitBehavior {
		return true
	}
	switch n.Data {
	case "button", "summary":
		return true
	case "a":
		return n.GetAttribute("href") != ""
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		switch typ {
		case "submit", "reset", "button", "image", "checkbox", "radio", "file":
			return true
		}
	}
	return false
}

func optionValue(n *dom.Node) string {
	if n.HasAttribute("value") {
		return n.GetAttribute("value")
	}
	return optionTextValue(n.TextContent())
}

func optionTextValue(text string) string {
	return dom.NormalizeOptionText(text)
}

func SelectedOption(selectNode *dom.Node) *dom.Node {
	return selectNode.SelectedOption()
}

func (s *Session) ToggleControl(n *dom.Node) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.clearValidationBubbleLocked()
	if n == nil || !n.Element() {
		return false
	}
	if dom.IsDisableableFormControl(n) && dom.IsFormControlDisabled(n) {
		return false
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	switch typ {
	case "checkbox":
		SetChecked(n, !IsChecked(n))
		n.UserInteracted = true
		n.MarkStyleDirty()
		dom.DispatchEvent(n, dom.NewTrustedEvent("change", true, true))
		dom.DispatchEvent(n, dom.NewTrustedEvent("input", true, true))
		return true
	case "radio":
		name := n.GetAttribute("name")
		form := n.Parent
		for form != nil && form.Data != "form" {
			form = form.Parent
		}
		root := &s.Doc.Node
		if form != nil {
			root = form
		}
		uncheckRadioGroup(root, name, n)
		SetChecked(n, true)
		n.UserInteracted = true
		n.MarkStyleDirty()
		dom.DispatchEvent(n, dom.NewTrustedEvent("change", true, true))
		dom.DispatchEvent(n, dom.NewTrustedEvent("input", true, true))
		return true
	}
	return false
}

func uncheckRadioGroup(root *dom.Node, name string, keep *dom.Node) {
	if root == nil {
		return
	}
	if root.Element() && root.Data == "input" &&
		strings.ToLower(root.GetAttribute("type")) == "radio" &&
		root.GetAttribute("name") == name && root != keep {
		SetChecked(root, false)
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		uncheckRadioGroup(c, name, keep)
	}
}
