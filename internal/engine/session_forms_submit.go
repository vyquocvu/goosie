package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

type FormSubmission struct {
	Action  string
	Method  string
	Enctype string
	Target  string
	Data    []FormData
	Encoded string
}

func (s *Session) SubmitForm(form, submitter *dom.Node) {
	s.submitForm(form, submitter)
}

func (s *Session) queueDialogClose(node *dom.Node) {
	if node == nil {
		return
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		return
	}
	rt.QueueTask(func() {
		dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
	})
}

func markFormControlsUserInteracted(form *dom.Node) {
	if form == nil {
		return
	}
	form.Walk(func(n *dom.Node) bool {
		if n.Element() && isConstraintControl(n) && formForControl(n) == form && !isBarredFromConstraintValidation(n) {
			n.UserInteracted = true
			n.MarkStyleDirty()
		}
		return true
	})
}

func (s *Session) submitForm(form, submitter *dom.Node) {
	if form == nil {
		return
	}
	s.opMu.Lock()
	s.clearValidationBubbleLocked()
	var invalid []*dom.Node
	if !form.HasAttribute("novalidate") && !SubmitterNoValidate(submitter) {
		invalid = s.validateForm(form)
		markFormControlsUserInteracted(form)
	}
	if len(invalid) > 0 {
		form.UserInteracted = true
		for _, control := range invalid {
			control.UserInteracted = true
			control.MarkStyleDirty()
		}
	}
	s.opMu.Unlock()
	if len(invalid) > 0 {
		for _, control := range invalid {
			dom.DispatchEvent(control, dom.NewTrustedEvent("invalid", false, false))
		}
		s.setFocusedNodeUnlocked(invalid[0])
		s.opMu.Lock()
		s.validationAnchor = invalid[0]
		s.validationMessage = constraintValidationMessage(invalid[0])
		s.opMu.Unlock()
		return
	}
	ev := dom.NewTrustedSubmitEvent("submit", true, true, submitter)
	if !dom.DispatchEvent(form, &ev.Event) {
		return
	}
	s.opMu.Lock()
	data := s.collectFormData(form, submitter)
	method := FormMethodFor(form, submitter)
	if strings.EqualFold(method, "dialog") {
		for cur := form.Parent; cur != nil; cur = cur.Parent {
			if cur.Element() && cur.Data == "dialog" {
				cur.RemoveAttribute("open")
				cur.IsModal = false
				previous := s.dialogFocusReturnLocked(cur)
				s.opMu.Unlock()
				if previous != nil {
					s.setFocusedNodeUnlocked(previous)
				}
				s.queueDialogClose(cur)
				return
			}
		}
		s.opMu.Unlock()
		return
	}
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil && (strings.EqualFold(method, "GET") || strings.EqualFold(method, "POST")) &&
		rt.NavigateFormTargetToFrame(form, submitter) {
		return
	}
	s.opMu.Lock()
	action := FormActionFor(form, submitter)
	declaredEnctype := FormEnctypeFor(form, submitter)
	enctype := "application/x-www-form-urlencoded"
	var encoded string
	switch {
	case strings.EqualFold(method, "GET"):
		encoded = EncodeFormURLEncoded(data)
	case declaredEnctype == "text/plain":
		enctype = "text/plain"
		encoded = EncodeFormPlainText(data)
	case declaredEnctype == "multipart/form-data":
		boundary, body, err := EncodeFormMultipart(data)
		if err == nil {
			enctype = "multipart/form-data; boundary=" + boundary
			encoded = string(body)
		} else {
			encoded = EncodeFormURLEncoded(data)
		}
	default:
		encoded = EncodeFormURLEncoded(data)
	}

	s.submittedForm = &FormSubmission{
		Action:  action,
		Method:  method,
		Enctype: enctype,
		Target:  FormTargetFor(form, submitter),
		Data:    data,
		Encoded: encoded,
	}
	s.opMu.Unlock()
}

func (s *Session) PopSubmittedForm() (*FormSubmission, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.submittedForm == nil {
		return nil, false
	}
	sub := s.submittedForm
	s.submittedForm = nil
	return sub, true
}

func (s *Session) ResetForm(form *dom.Node) {
	if form == nil {
		return
	}
	ev := dom.NewTrustedEvent("reset", false, true)
	if !dom.DispatchEvent(form, ev) {
		return
	}

	var resetNode func(n *dom.Node)
	resetNode = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Element() {
			if n.Data == "input" || n.Data == "textarea" || n.Data == "select" {
				n.UserInteracted = false
				n.ValueChangedByUser = false
				n.MarkStyleDirty()
			}
			switch n.Data {
			case "input":
				typ := strings.ToLower(n.GetAttribute("type"))
				switch typ {
				case "checkbox", "radio":
					n.ResetInputChecked()
					if typ == "radio" && n.InputChecked() {
						reconcileFormRadioGroups(form)
					}
				case "submit", "reset", "button", "image":
				default:
					n.ResetInputControlValue()
					if s.jsRT != nil {
						s.jsRT.RefreshInputPatternMismatch(n)
					}
				}
			case "textarea":
				n.ResetInputControlValue()
			case "select":
				n.SelectNoSelection = false
				for _, option := range dom.SelectOptions(n) {
					option.ResetOptionSelectedness()
				}
				dom.NormalizeSelectSelectedness(n)
			case "output":
				if s.jsRT != nil {
					s.jsRT.ResetOutputElement(n)
				} else {
					value := n.ResetOutputControlValue()
					for child := n.FirstChild; child != nil; {
						next := child.NextSibling
						n.RemoveChild(child)
						child = next
					}
					if value != "" && n.Doc != nil {
						n.AppendChild(n.Doc.NewText(value))
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			resetNode(c)
		}
	}
	resetNode(form)
}

func reconcileFormRadioGroups(form *dom.Node) {
	if form == nil {
		return
	}
	checked := make(map[string]*dom.Node)
	form.Walk(func(node *dom.Node) bool {
		if !node.Element() || node.Data != "input" || !strings.EqualFold(node.GetAttribute("type"), "radio") || !node.InputChecked() {
			return true
		}
		name := node.GetAttribute("name")
		if name == "" {
			return true
		}
		if earlier := checked[name]; earlier != nil {
			earlier.SetInputChecked(false, true)
		}
		checked[name] = node
		return true
	})
}
