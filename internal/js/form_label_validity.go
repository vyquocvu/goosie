package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) cancelPlannedFormNavigation(frame *dom.Node) {
	if frame == nil {
		return
	}
	r.nextIFrameNavigationID(frame)
	delete(r.plannedIFrameGETURLs, frame)
	delete(r.iframeFormRequests, frame)
	pending := r.pendingIFrames[:0]
	for _, queued := range r.pendingIFrames {
		if queued != frame {
			pending = append(pending, queued)
		}
	}
	r.pendingIFrames = pending
}

func (r *Runtime) installLabelInterface(proto *goja.Object) {
	_ = proto.DefineAccessorProperty("control", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.wrapNode(r.labelControl(r.getNode(call.This)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("form", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		control := r.labelControl(r.getNode(call.This))
		if control == nil {
			return goja.Null()
		}
		return r.wrapNode(r.formOwner(control))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) walkNodeTreeScope(node *dom.Node, fn func(*dom.Node) bool) {
	if node == nil || fn == nil {
		return
	}
	if sr := r.shadowRootContainingNode(node); sr != nil {
		for child := sr.FirstChild; child != nil; child = child.NextSibling {
			if !child.Walk(fn) {
				return
			}
		}
		return
	}
	if node.Doc != nil {
		node.Doc.Node.Walk(fn)
	}
}

func (r *Runtime) labelControl(label *dom.Node) *dom.Node {
	if label == nil || label.Data != "label" {
		return nil
	}
	if id, hasFor := nullNamespaceAttribute(label, "for"); hasFor {
		if id == "" {
			return nil
		}
		var target *dom.Node
		r.walkNodeTreeScope(label, func(node *dom.Node) bool {
			if node.Element() && node.GetAttribute("id") == id {
				target = node
				return false
			}
			return true
		})
		if target != nil && (isLabelableElement(target) || r.isFormAssociatedCustomElement(target)) {
			return target
		}
		return nil
	}
	var found *dom.Node
	var visit func(*dom.Node) bool
	visit = func(root *dom.Node) bool {
		for node := root; node != nil; node = node.NextSibling {
			if node != label && node.Element() && (isLabelableElement(node) || r.isFormAssociatedCustomElement(node)) {
				found = node
				return false
			}
			if node.Data != "template" && !visit(node.FirstChild) {
				return false
			}
		}
		return true
	}
	visit(label.FirstChild)
	return found
}

func isLabelableElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch node.Data {
	case "button", "meter", "output", "progress", "select", "textarea":
		return true
	case "input":
		return !strings.EqualFold(node.GetAttribute("type"), "hidden")
	default:
		return false
	}
}

func (r *Runtime) markFormControlsUserInteracted(form *dom.Node) {
	if form == nil {
		return
	}
	for _, control := range r.listedFormControls(form) {
		control.UserInteracted = true
		control.MarkStyleDirty()
	}
}

func (r *Runtime) checkFormValidity(form *dom.Node) bool {
	return r.checkFormValidityWithReport(form, false)
}

func (r *Runtime) checkFormValidityWithReport(form *dom.Node, report bool) bool {
	if form == nil || form.Data != "form" {
		return false
	}
	if r.formValidationInProgress[form] {
		return false
	}
	if r.formValidationInProgress == nil {
		r.formValidationInProgress = make(map[*dom.Node]bool)
	}
	r.formValidationInProgress[form] = true
	defer delete(r.formValidationInProgress, form)
	valid := true
	var firstInvalid *dom.Node
	dispatchInvalid := func(control *dom.Node) {
		if dom.DispatchEvent(control, dom.NewTrustedEvent("invalid", false, true)) && firstInvalid == nil {
			firstInvalid = control
		}
	}
	controls := r.listedFormControls(form)
	for _, control := range controls {
		if !r.formControlWillValidate(control) {
			continue
		}
		if r.isFormAssociatedCustomElement(control) {
			if state := r.elementInternals[control]; state != nil && !state.valid {
				valid = false
				dispatchInvalid(control)
			}
			continue
		}
		r.updateRangeValidity(control)
		if control.CustomValidityMessage != "" || r.inputTypeMismatch(control) || r.inputPatternMismatch(control) || control.RangeUnderflow || control.RangeOverflow || control.StepMismatch || dom.IsTooLong(control) || dom.IsTooShort(control) {
			valid = false
			dispatchInvalid(control)
			continue
		}
		if r.formControlValueMissing(control) {
			valid = false
			dispatchInvalid(control)
		}
	}
	if report && firstInvalid != nil {
		r.focusInvalidControl(firstInvalid)
	}
	return valid
}

func (r *Runtime) focusInvalidControl(control *dom.Node) {
	if r == nil || control == nil || r.opts.OnFocusChange == nil {
		return
	}
	focusTarget := control
	if state := r.elementInternals[control]; state != nil {
		if anchor := r.getNode(state.validationAnchor); anchor != nil {
			focusTarget = anchor
		}
	}
	r.opts.OnFocusChange(focusTarget, true)
}

func (r *Runtime) formControlWillValidate(control *dom.Node) bool {
	if control == nil || dom.IsFormControlDisabled(control) || control.HasAttribute("readonly") {
		return false
	}
	for parent := control.Parent; parent != nil; parent = parent.Parent {
		if parent.Namespace == dom.NSHTML && parent.Data == "datalist" {
			return false
		}
	}
	if r.isFormAssociatedCustomElement(control) {
		for parent := control.Parent; parent != nil; parent = parent.Parent {
			if parent.Data == "datalist" {
				return false
			}
			if parent.Data == "fieldset" && parent.HasAttribute("disabled") {
				var firstLegend *dom.Node
				for child := parent.FirstChild; child != nil; child = child.NextSibling {
					if child.Element() && child.Namespace == dom.NSHTML && child.Data == "legend" {
						firstLegend = child
						break
					}
				}
				if firstLegend == nil || !containsNodeIncludingShadow(firstLegend, control) {
					return false
				}
			}
		}
		return true
	}
	switch control.Data {
	case "input":
		typ := strings.ToLower(control.GetAttribute("type"))
		switch typ {
		case "hidden", "button", "reset":
			return false
		}
		return true
	case "button":
		typ := strings.ToLower(control.GetAttribute("type"))
		return typ != "button" && typ != "reset"
	case "select", "textarea":
		return true
	default:
		return false
	}
}
